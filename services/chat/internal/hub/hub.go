package hub

import (
	notifyserv "chatflow/gen/notify_service/v1"
	"chatflow/services/chat/internal/protocol"
	"context"
	"encoding/json"
	"log"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	nullLength = 0
	StatusOffline
	StatusOnline = 1
)

type Hub struct {
	notifyserv.UnimplementedNotifyDeliveryServiceServer
	conns map[int]map[*Conn]struct{}
	mu    sync.RWMutex
}

func New() *Hub {

	return &Hub{
		conns: make(map[int]map[*Conn]struct{}),
		mu:    sync.RWMutex{},
	}
}

type Conn struct {
	ws     *websocket.Conn
	ch     chan protocol.Data
	userID int
	done   <-chan struct{}
}

func (h *Hub) SendNotify(_ context.Context, req *notifyserv.NotifyRequest) (*notifyserv.NotifyResponse, error) {
	if req.GetUserID() <= 0 || req.GetNotification().GetMessageId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "invalid notification")
	}

	notify, err := json.Marshal(req.GetNotification())
	if err != nil {
		return nil, err
	}

	h.Send([]int{int(req.GetUserID())}, &protocol.Data{
		Type:    protocol.NotificationType,
		Payload: notify,
	})
	return &notifyserv.NotifyResponse{}, nil
}

func (h *Hub) Add(userID int, conn *websocket.Conn, msgChan chan protocol.Data, done <-chan struct{}) (*Conn, int) {

	status := StatusOffline
	userConn := &Conn{
		ws:     conn,
		ch:     msgChan,
		userID: userID,
		done:   done,
	}

	h.mu.Lock()

	if h.conns[userID] == nil {
		status = StatusOnline
		h.conns[userID] = map[*Conn]struct{}{}
	}
	h.conns[userID][userConn] = struct{}{}

	h.mu.Unlock()

	return userConn, status
}

func (h *Hub) Send(userIDs []int, message *protocol.Data) {

	var conns = make([]*Conn, nullLength, len(userIDs))

	h.mu.RLock()
	for _, userID := range userIDs {
		for c := range h.conns[userID] {
			conns = append(conns, c)
		}
	}
	h.mu.RUnlock()

	for _, c := range conns {
		select {
		case c.ch <- *message:
		case <-c.done:
		default:
			h.RemoveConn(c)
			_ = c.ws.Close()
		}
	}
}

func (h *Hub) RemoveConn(c *Conn) int {

	status := StatusOnline

	h.mu.Lock()

	delete(h.conns[c.userID], c)
	if len(h.conns[c.userID]) == nullLength {
		status = StatusOffline
		delete(h.conns, c.userID)
	}

	h.mu.Unlock()

	return status
}

func (h *Hub) Close() {

	h.mu.Lock()
	conns := make([]*Conn, nullLength, len(h.conns))

	for _, k := range h.conns {
		conn := slices.Collect(maps.Keys(k))
		conns = append(conns, conn...)
	}

	clear(h.conns)
	h.mu.Unlock()

	deadline := time.Now().Add(time.Second)
	for _, c := range conns {
		if err := c.ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseGoingAway, "server shutdown"), deadline); err != nil {
			log.Println(err)
		}
		_ = c.ws.Close()
	}
}

func (h *Hub) OnlineUsers() []int {

	h.mu.RLock()
	users := slices.Collect(maps.Keys(h.conns))
	h.mu.RUnlock()

	return users
}
