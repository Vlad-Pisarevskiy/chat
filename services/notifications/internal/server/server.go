package server

import (
	"context"
	"encoding/json"
	"log"
	"time"

	notifyserv "chatflow/gen/notify_service/v1"
	"chatflow/services/notifications/internal/model"
	"chatflow/services/notifications/internal/repository"
	"chatflow/services/notifications/internal/service"

	"github.com/twmb/franz-go/pkg/kgo"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	notifyserv.UnimplementedNotifyServiceServer
	service *service.Service
	client  *kgo.Client
	outbox  *repository.OutboxRepository
}

func NewServer(service *service.Service, client *kgo.Client, outbox *repository.OutboxRepository) *Server {
	return &Server{service: service, client: client, outbox: outbox}
}

func (s *Server) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		fetches := s.client.PollRecords(ctx, 1)
		for _, fetchErr := range fetches.Errors() {
			if ctx.Err() == nil {
				log.Printf("kafka fetch: %v", fetchErr)
			}
		}

		for _, record := range fetches.Records() {
			var notification model.Notification
			if err := json.Unmarshal(record.Value, &notification); err != nil || notification.MessageID <= 0 {
				log.Printf("invalid notification at %s/%d/%d: %v", record.Topic, record.Partition, record.Offset, err)
			} else {
				saveCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
				err := s.service.SaveNotify(saveCtx, notification)
				cancel()
				if err != nil {
					return err
				}
			}
			commitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := s.client.CommitRecords(commitCtx, record)
			cancel()
			if err != nil {
				return err
			}
		}
		s.client.AllowRebalance()
	}
	return ctx.Err()
}

func (s *Server) CheckNotify(ctx context.Context, req *notifyserv.CheckNotifyRequest) (*notifyserv.CheckNotifyResponse, error) {
	notifications, err := s.outbox.Pending(ctx, req.GetUserID())
	if err != nil {
		return nil, status.Error(codes.Internal, "could not load notifications")
	}
	return &notifyserv.CheckNotifyResponse{Notifications: notifications}, nil
}

func (s *Server) AckNotify(ctx context.Context, req *notifyserv.AckNotifyRequest) (*notifyserv.AckNotifyResponse, error) {
	if err := s.outbox.Ack(ctx, req.GetUserID(), req.GetMessageId()); err != nil {
		return nil, status.Error(codes.Internal, "could not acknowledge notification")
	}
	return &notifyserv.AckNotifyResponse{}, nil
}
