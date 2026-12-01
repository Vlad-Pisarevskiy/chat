package notifications_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/twmb/franz-go/pkg/kgo"
)

func TestNotificationDelivery(t *testing.T) {
	baseURL := os.Getenv("NOTIFICATIONS_TEST_URL")
	if baseURL == "" {
		t.Skip("NOTIFICATIONS_TEST_URL is not set")
	}
	broker := os.Getenv("NOTIFICATIONS_TEST_BROKER")
	mailpit := os.Getenv("NOTIFICATIONS_TEST_MAILPIT")
	if broker == "" || mailpit == "" {
		t.Fatal("NOTIFICATIONS_TEST_BROKER and NOTIFICATIONS_TEST_MAILPIT are required")
	}

	httpClient := &http.Client{Timeout: 5 * time.Second}
	request := func(method, path string, cookie *http.Cookie, body any, wantStatus int) (*http.Response, []byte) {
		t.Helper()
		var data io.Reader
		if body != nil {
			jsonBody, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			data = bytes.NewReader(jsonBody)
		}
		req, err := http.NewRequest(method, baseURL+path, data)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		content, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != wantStatus {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, resp.StatusCode, wantStatus, content)
		}
		return resp, content
	}

	suffix := uuid.NewString()[:8]
	userID := regexp.MustCompile(`const myUserId\s*=\s*(\d+)`)
	register := func(name, email string) (*http.Cookie, int) {
		t.Helper()
		login := name + "_" + suffix
		credentials := map[string]string{"login": login, "password": "test-password"}
		request(http.MethodPost, "/auth/register", nil, map[string]string{
			"name": name, "login": login, "password": credentials["password"], "email": email,
		}, http.StatusCreated)
		resp, _ := request(http.MethodPost, "/auth/login", nil, credentials, http.StatusOK)
		for _, cookie := range resp.Cookies() {
			if cookie.Name == "token" && cookie.Value != "" {
				_, page := request(http.MethodGet, "/users/", cookie, nil, http.StatusOK)
				match := userID.FindSubmatch(page)
				if len(match) != 2 {
					t.Fatal("user ID is missing from the chat page")
				}
				id, err := strconv.Atoi(string(match[1]))
				if err != nil {
					t.Fatal(err)
				}
				return cookie, id
			}
		}
		t.Fatal("login token is missing")
		return nil, 0
	}

	email := "reader-" + suffix + "@example.com"
	senderCookie, senderID := register("sender", "")
	onlineCookie, onlineID := register("online", email)
	offlineCookie, offlineID := register("offline", "")

	connect := func(cookie *http.Cookie) *websocket.Conn {
		t.Helper()
		header := make(http.Header)
		header.Set("Cookie", cookie.Name+"="+cookie.Value)
		socketURL := "ws" + strings.TrimPrefix(baseURL, "http") + "/ws/"
		conn, _, err := websocket.DefaultDialer.Dial(socketURL, header)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return conn
	}
	type payload struct {
		MessageID int    `json:"message_id"`
		ChatID    int    `json:"chat_id"`
		Preview   string `json:"preview"`
	}
	type frame struct {
		Type    string  `json:"type"`
		Payload payload `json:"payload"`
	}
	read := func(conn *websocket.Conn, frameType string, timeout time.Duration) (payload, error) {
		t.Helper()
		if err := conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
			t.Fatal(err)
		}
		for {
			var received frame
			if err := conn.ReadJSON(&received); err != nil {
				return payload{}, err
			}
			if received.Type == frameType {
				return received.Payload, nil
			}
		}
	}
	write := func(conn *websocket.Conn, frameType string, payload any) {
		t.Helper()
		if err := conn.WriteJSON(map[string]any{"type": frameType, "payload": payload}); err != nil {
			t.Fatal(err)
		}
	}
	receive := func(conn *websocket.Conn, wantID int, preview string) {
		t.Helper()
		got, err := read(conn, "notification", 10*time.Second)
		if err != nil || got.MessageID != wantID || got.Preview != preview {
			t.Fatalf("notification: got %+v, %v, want message %d with preview %q", got, err, wantID, preview)
		}
		write(conn, "notification_ack", payload{MessageID: wantID})
	}
	assertQuiet := func(conn *websocket.Conn) {
		t.Helper()
		got, err := read(conn, "notification", 2*time.Second)
		var netErr net.Error
		if !errors.As(err, &netErr) || !netErr.Timeout() {
			t.Fatalf("expected no notifications, got %+v, %v", got, err)
		}
	}

	sender, online := connect(senderCookie), connect(onlineCookie)
	_, group := request(http.MethodPost, "/chats/group", senderCookie, map[string]any{
		"name": "Notifications", "member_ids": []int{onlineID, offlineID},
	}, http.StatusCreated)
	var chat payload
	if err := json.Unmarshal(group, &chat); err != nil || chat.ChatID <= 0 {
		t.Fatalf("group response: %s, %v", group, err)
	}

	preview := "Привет"
	write(sender, "send", map[string]any{"chat_id": chat.ChatID, "body": preview, "client_msg_id": uuid.NewString()})
	sent, err := read(sender, "ack", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	receive(online, sent.MessageID, preview)
	offline := connect(offlineCookie)
	receive(offline, sent.MessageID, preview)

	// Replay the same Kafka event after both recipients acknowledged it.
	kafka, err := kgo.NewClient(kgo.SeedBrokers(broker))
	if err != nil {
		t.Fatal(err)
	}
	defer kafka.Close()
	event, err := json.Marshal(map[string]any{
		"message_id": sent.MessageID, "chat_id": chat.ChatID, "sender_id": senderID,
		"recipients_ids": []int{senderID, onlineID, offlineID}, "title": "sender", "preview": preview,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := kafka.ProduceSync(ctx, &kgo.Record{
		Topic: "notifications", Key: []byte(strconv.Itoa(chat.ChatID)), Value: event,
	}).FirstErr(); err != nil {
		t.Fatal(err)
	}
	assertQuiet(online)
	assertQuiet(sender)
	assertQuiet(connect(offlineCookie))

	deadline := time.Now().Add(5 * time.Second)
	for {
		response, err := httpClient.Get(mailpit + "/api/v1/search?query=" + url.QueryEscape("to:"+email))
		if err != nil {
			t.Fatal(err)
		}
		var search struct {
			Messages []struct{ Snippet string }
		}
		err = json.NewDecoder(response.Body).Decode(&search)
		response.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if len(search.Messages) == 1 && strings.Contains(search.Messages[0].Snippet, preview) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected one Mailpit message with %q, got %+v", preview, search.Messages)
		}
		time.Sleep(200 * time.Millisecond)
	}
}
