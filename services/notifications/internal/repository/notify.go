package repository

import (
	"context"

	"chatflow/services/notifications/internal/model"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type DBTX interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

type NotifyRepository struct {
	tx DBTX
}

func (r *NotifyRepository) SaveNotify(ctx context.Context, notification model.Notification) (int, error) {
	var id int
	err := r.tx.QueryRow(ctx, `
		INSERT INTO notifications (message_id, chat_id, sender_id, recipients_ids, title, preview, date)
		VALUES ($1, $2, $3, $4, $5, $6, now())
		ON CONFLICT (message_id) DO NOTHING
		RETURNING id`,
		notification.MessageID, notification.ChatID, notification.SenderID,
		notification.RecipientsIDs, notification.Title, notification.Preview).Scan(&id)
	return id, err
}
