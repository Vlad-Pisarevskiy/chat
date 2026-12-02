-- +goose Up
ALTER TABLE direct_chats
    DROP CONSTRAINT IF EXISTS direct_chats_chat_id_fkey,
    DROP CONSTRAINT IF EXISTS direct_chats_chat_id_key;

ALTER TABLE direct_chats
    ADD CONSTRAINT direct_chats_chat_id_fkey
        FOREIGN KEY (chat_id) REFERENCES chats (id) ON DELETE CASCADE NOT VALID;

DELETE FROM direct_chats AS direct
WHERE NOT EXISTS (SELECT 1 FROM chats WHERE id = direct.chat_id);

ALTER TABLE direct_chats VALIDATE CONSTRAINT direct_chats_chat_id_fkey;
ALTER TABLE direct_chats ADD CONSTRAINT direct_chats_chat_id_key UNIQUE (chat_id);

-- +goose Down
ALTER TABLE direct_chats
    DROP CONSTRAINT direct_chats_chat_id_fkey,
    DROP CONSTRAINT direct_chats_chat_id_key;
