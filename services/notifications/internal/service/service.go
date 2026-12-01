package service

import (
	"context"
	"errors"

	"chatflow/services/notifications/internal/model"
	"chatflow/services/notifications/internal/repository"

	"github.com/jackc/pgx/v5"
)

type Service struct {
	uow *repository.UnitOfWork
}

func NewService(db *repository.UnitOfWork) *Service {
	return &Service{uow: db}
}

func (s *Service) SaveNotify(ctx context.Context, notify model.Notification) error {
	return s.uow.Do(ctx, func(r repository.Repos) error {
		id, err := r.Notify.SaveNotify(ctx, notify)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return r.Outbox.AddTasks(ctx, id, notify)
	})
}
