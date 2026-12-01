-- +goose Up
ALTER TABLE notifications
    ADD PRIMARY KEY (id),
    ALTER COLUMN chat_id TYPE BIGINT,
    ALTER COLUMN sender_id TYPE BIGINT,
    ALTER COLUMN recipients_ids TYPE BIGINT[],
    ADD COLUMN message_id BIGINT UNIQUE;

ALTER TABLE outbox
    ADD COLUMN id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    ADD COLUMN notification_id INT REFERENCES notifications(id),
    ADD COLUMN recipient_id BIGINT,
    ADD COLUMN next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ADD UNIQUE (notification_id, recipient_id, type);

CREATE INDEX outbox_ready ON outbox (next_attempt_at, id)
    WHERE status = 'pending' AND notification_id IS NOT NULL;
CREATE INDEX outbox_pending_websocket ON outbox (recipient_id, id)
    WHERE status = 'pending' AND type = 'websocket';

-- +goose Down
DROP INDEX outbox_pending_websocket;
DROP INDEX outbox_ready;
ALTER TABLE outbox DROP COLUMN next_attempt_at, DROP COLUMN recipient_id,
    DROP COLUMN notification_id, DROP COLUMN id;
ALTER TABLE notifications DROP COLUMN message_id, DROP CONSTRAINT notifications_pkey,
    ALTER COLUMN chat_id TYPE INT, ALTER COLUMN sender_id TYPE INT,
    ALTER COLUMN recipients_ids TYPE INT[];
