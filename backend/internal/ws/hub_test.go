package ws

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/auth"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestHubBroadcastAndOrigin(t *testing.T) {
	aliceID := pgtype.UUID{Bytes: [16]byte{1}, Valid: true}
	bobID := pgtype.UUID{Bytes: [16]byte{2}, Valid: true}

	hub := NewHub("http://localhost:5173", zap.NewNop())

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(auth.ContextWithUser(r.Context(), auth.SessionUser{
			UserID:   aliceID,
			Username: "alice",
		}))
		hub.ServeHTTP(w, r)
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")

	t.Run("rejects mismatched origin (CSWSH defense)", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		_, resp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": []string{"https://evil.example"}},
		})
		require.Error(t, err)
		if resp != nil {
			require.Equal(t, http.StatusForbidden, resp.StatusCode)
		}
	})

	t.Run("accepts matching origin and delivers broadcast only to target user", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": []string{"http://localhost:5173"}},
		})
		require.NoError(t, err)
		defer func() { _ = conn.CloseNow() }()

		require.Eventually(t, func() bool {
			hub.mu.RLock()
			defer hub.mu.RUnlock()
			return len(hub.clients[aliceID.String()]) == 1
		}, time.Second, 5*time.Millisecond)

		// Broadcast to Bob first — Alice should not receive it.
		hub.BroadcastToUsers([]pgtype.UUID{bobID}, map[string]string{"type": "bob.only"})
		// Broadcast to Alice.
		hub.BroadcastToUsers([]pgtype.UUID{aliceID}, map[string]string{"type": "message.created"})

		_, data, err := conn.Read(ctx)
		require.NoError(t, err)
		require.JSONEq(t, `{"type":"message.created"}`, string(data))
	})
}
