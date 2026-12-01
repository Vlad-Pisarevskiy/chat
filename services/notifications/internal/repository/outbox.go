package repository

import (
	"context"

	notifyserv "chatflow/gen/notify_service/v1"
	"chatflow/services/notifications/internal/model"

	"github.com/jackc/pgx/v5"
)

type OutboxRepository struct {
	tx DBTX
}

type OutboxTask struct {
	ID           int64
	Type         string
	RecipientID  int64
	Notification notifyserv.Notification
}

func NewOutboxRepo(tx DBTX) *OutboxRepository {
	return &OutboxRepository{tx: tx}
}

func (r *OutboxRepository) AddTasks(ctx context.Context, id int, notification model.Notification) error {
	_, err := r.tx.Exec(ctx, `
		INSERT INTO outbox (notification_id, recipient_id, type, status)
		SELECT $1, recipient, channel, 'pending'
		FROM unnest($2::bigint[]) AS recipient
		CROSS JOIN (VALUES ('mail'), ('websocket')) AS channels(channel)
		WHERE recipient <> $3
		ON CONFLICT (notification_id, recipient_id, type) DO NOTHING`,
		id, notification.RecipientsIDs, notification.SenderID)
	return err
}

func (r *OutboxRepository) NextTask(ctx context.Context) (*OutboxTask, error) {
	var task OutboxTask
	err := r.tx.QueryRow(ctx, `
		UPDATE outbox o
		SET next_attempt_at = now() + interval '30 seconds'
		FROM notifications n
		WHERE n.id = o.notification_id AND o.id = (
			SELECT id FROM outbox
			WHERE status = 'pending' AND notification_id IS NOT NULL AND next_attempt_at <= now()
			ORDER BY next_attempt_at, id
			LIMIT 1 FOR UPDATE SKIP LOCKED
		)
		RETURNING o.id, o.type, o.recipient_id, n.message_id, n.chat_id, n.title, n.preview`,
	).Scan(&task.ID, &task.Type, &task.RecipientID, &task.Notification.MessageId,
		&task.Notification.ChatId, &task.Notification.Title, &task.Notification.Preview)
	return &task, err
}

func (r *OutboxRepository) CompleteMail(ctx context.Context, id int64) error {
	_, err := r.tx.Exec(ctx, `UPDATE outbox SET status = 'done' WHERE id = $1`, id)
	return err
}

func (r *OutboxRepository) Pending(ctx context.Context, userID int64) ([]*notifyserv.Notification, error) {
	rows, err := r.tx.Query(ctx, `
		SELECT n.message_id, n.chat_id, n.title, n.preview
		FROM outbox o JOIN notifications n ON n.id = o.notification_id
		WHERE o.recipient_id = $1 AND o.type = 'websocket' AND o.status = 'pending'
		ORDER BY o.id`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*notifyserv.Notification, error) {
		var notification notifyserv.Notification
		err := row.Scan(&notification.MessageId, &notification.ChatId, &notification.Title, &notification.Preview)
		return &notification, err
	})
}

func (r *OutboxRepository) Ack(ctx context.Context, userID, messageID int64) error {
	_, err := r.tx.Exec(ctx, `
		UPDATE outbox o SET status = 'done'
		FROM notifications n
		WHERE n.id = o.notification_id AND n.message_id = $1
		  AND o.recipient_id = $2 AND o.type = 'websocket' AND o.status = 'pending'`,
		messageID, userID)
	return err
}
