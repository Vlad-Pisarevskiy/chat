package model

type Notification struct {
	MessageID     int64   `json:"message_id"`
	ChatID        int64   `json:"chat_id"`
	SenderID      int64   `json:"sender_id"`
	RecipientsIDs []int64 `json:"recipients_ids"`
	Title         string  `json:"title"`
	Preview       string  `json:"preview"`
}
