package worker

import (
	"context"
	"errors"
	"log"
	"time"

	authserv "chatflow/gen/auth_service/v1"
	notifyserv "chatflow/gen/notify_service/v1"
	"chatflow/services/notifications/internal/repository"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Worker struct {
	mail          *Mail
	users         authserv.UserServiceClient
	notifications notifyserv.NotifyDeliveryServiceClient
	outbox        *repository.OutboxRepository
}

func NewWorker(outbox *repository.OutboxRepository, mail *Mail, users authserv.UserServiceClient, notifications notifyserv.NotifyDeliveryServiceClient) *Worker {
	return &Worker{mail: mail, users: users, notifications: notifications, outbox: outbox}
}

func (w *Worker) Run(ctx context.Context) error {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		task, err := w.outbox.NextTask(ctx)
		switch {
		case err == nil:
			taskCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := w.process(taskCtx, task)
			cancel()
			if err != nil {
				log.Printf("notification task %d: %v", task.ID, err)
			}
			continue
		case !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil:
			log.Printf("notification outbox: %v", err)
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
	return ctx.Err()
}

func (w *Worker) process(ctx context.Context, task *repository.OutboxTask) error {
	if task.Type == "websocket" {
		_, err := w.notifications.SendNotify(ctx, &notifyserv.NotifyRequest{
			UserID: task.RecipientID, Notification: &task.Notification,
		})
		return err
	}

	user, err := w.users.UserByID(ctx, &authserv.UserByIDRequest{Id: task.RecipientID})
	if err != nil && status.Code(err) != codes.NotFound {
		return err
	}
	if email := user.GetEmail(); email != "" {
		if err := w.mail.Send(ctx, email, task.Notification.Title, task.Notification.Preview); err != nil {
			return err
		}
	}
	return w.outbox.CompleteMail(ctx, task.ID)
}
