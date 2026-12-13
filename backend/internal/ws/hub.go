package ws

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/auth"
	"go.uber.org/zap"
)

const (
	outboundQueueSize = 64
	maxReadBytes      = 32 * 1024
	heartbeatInterval = 25 * time.Second
	writeTimeout      = 10 * time.Second
)

type client struct {
	userID string
	conn   *websocket.Conn
	send   chan []byte
	hub    *Hub
	once   sync.Once
}

func (c *client) close() {
	c.once.Do(func() {
		c.hub.unregister(c)
		close(c.send)
		_ = c.conn.Close(websocket.StatusNormalClosure, "")
	})
}

// Hub manages authenticated WebSocket connections and non-blocking fan-out.
type Hub struct {
	mu            sync.RWMutex
	clients       map[string]map[*client]struct{}
	originPattern string
	log           *zap.Logger
}

// NewHub creates a WebSocket Hub enforcing strict origin checks against frontendOrigin.
func NewHub(frontendOrigin string, log *zap.Logger) *Hub {
	pattern := ""
	if u, err := url.Parse(frontendOrigin); err == nil && u.Host != "" {
		pattern = u.Host
	}
	return &Hub{
		clients:       make(map[string]map[*client]struct{}),
		originPattern: pattern,
		log:           log,
	}
}

func (h *Hub) register(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.clients[c.userID] == nil {
		h.clients[c.userID] = make(map[*client]struct{})
	}
	h.clients[c.userID][c] = struct{}{}
}

func (h *Hub) unregister(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if conns, ok := h.clients[c.userID]; ok {
		delete(conns, c)
		if len(conns) == 0 {
			delete(h.clients, c.userID)
		}
	}
}

// BroadcastToUsers delivers an event to all active connections for the given user IDs without blocking.
func (h *Hub) BroadcastToUsers(userIDs []pgtype.UUID, event any) {
	payload, err := json.Marshal(event)
	if err != nil {
		h.log.Warn("failed to marshal ws event", zap.Error(err))
		return
	}

	h.mu.RLock()
	var targets []*client
	for _, uid := range userIDs {
		for c := range h.clients[uid.String()] {
			targets = append(targets, c)
		}
	}
	h.mu.RUnlock()

	for _, c := range targets {
		select {
		case c.send <- payload:
		default:
			// Slow consumer: disconnect rather than stalling other clients.
			go c.close()
		}
	}
}

// ServeHTTP upgrades an authenticated request to a WebSocket connection.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	var opts *websocket.AcceptOptions
	if h.originPattern != "" {
		opts = &websocket.AcceptOptions{
			OriginPatterns: []string{h.originPattern},
		}
	}

	conn, err := websocket.Accept(w, r, opts)
	if err != nil {
		h.log.Warn("websocket accept failed", zap.Error(err))
		return
	}
	conn.SetReadLimit(maxReadBytes)

	c := &client{
		userID: u.UserID.String(),
		conn:   conn,
		send:   make(chan []byte, outboundQueueSize),
		hub:    h,
	}
	h.register(c)

	go c.writePump(r.Context())
	c.readPump(r.Context())
}

func (c *client) readPump(ctx context.Context) {
	defer c.close()
	for {
		if _, _, err := c.conn.Read(ctx); err != nil {
			return
		}
	}
}

func (c *client) writePump(ctx context.Context) {
	ticker := time.NewTicker(heartbeatInterval)
	defer func() {
		ticker.Stop()
		c.close()
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-c.send:
			if !ok {
				return
			}
			wCtx, cancel := context.WithTimeout(ctx, writeTimeout)
			err := c.conn.Write(wCtx, websocket.MessageText, msg)
			cancel()
			if err != nil {
				return
			}
		case <-ticker.C:
			pCtx, cancel := context.WithTimeout(ctx, writeTimeout)
			err := c.conn.Ping(pCtx)
			cancel()
			if err != nil {
				return
			}
		}
	}
}
