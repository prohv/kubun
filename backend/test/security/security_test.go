package security_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kubun/kubun/backend/internal/ai"
	"github.com/kubun/kubun/backend/internal/auth"
	"github.com/kubun/kubun/backend/internal/consent"
	"github.com/kubun/kubun/backend/internal/conversations"
	"github.com/kubun/kubun/backend/internal/e2ee"
	"github.com/kubun/kubun/backend/internal/intelligence"
	"github.com/kubun/kubun/backend/internal/messages"
	"github.com/kubun/kubun/backend/internal/platform/database"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/kubun/kubun/backend/internal/worker"
	"github.com/kubun/kubun/backend/internal/ws"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

const testFrontendOrigin = "https://app.kubun.test"

type testEnv struct {
	pool   *pgxpool.Pool
	q      *db.Queries
	router http.Handler
}

func setupTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}

	ctx := context.Background()
	pool, err := database.NewPool(ctx, dsn)
	require.NoError(t, err)

	lockConn, err := pool.Acquire(ctx)
	require.NoError(t, err)
	_, err = lockConn.Exec(ctx, `SELECT pg_advisory_lock(84729104)`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = lockConn.Exec(context.Background(), `SELECT pg_advisory_unlock(84729104)`)
		lockConn.Release()
		pool.Close()
	})

	require.NoError(t, database.MigrateUp(ctx, pool))

	_, err = pool.Exec(ctx, `
		TRUNCATE TABLE
			e2ee_commits, e2ee_key_packages, user_devices,
			ai_usage, processing_jobs, intelligence_snapshots, ai_processing_state,
			consent_records, conversation_categories, categories,
			invitations, attachments, messages, conversation_members, conversations,
			sessions, oauth_accounts, users
		RESTART IDENTITY CASCADE
	`)
	require.NoError(t, err)

	q := db.New(pool)
	log := zap.NewNop()
	wsHub := ws.NewHub(testFrontendOrigin, log)
	convH := conversations.NewHandler(conversations.NewPGStore(pool), log)
	msgH := messages.NewHandler(messages.NewPGStore(pool), wsHub, log)
	consentH := consent.NewHandler(consent.NewPGStore(pool), wsHub, log)
	intelH := intelligence.NewHandler(intelligence.NewPGStore(pool), nil, log)
	e2eeH := e2ee.NewHandler(e2ee.NewPGStore(pool), wsHub, log)

	r := chi.NewRouter()
	r.Group(func(wr chi.Router) {
		wr.Use(auth.RequireAuth(q))
		wr.Use(auth.RequireOnboarded)
		wr.Get("/api/v1/ws", wsHub.ServeHTTP)
	})
	r.Route("/api/v1", func(api chi.Router) {
		api.Use(auth.CSRFMiddleware(testFrontendOrigin))
		api.Use(auth.RequireAuth(q))
		api.Use(auth.RequireOnboarded)

		api.Post("/conversations", convH.Create)
		api.Get("/conversations/{id}", convH.Get)
		api.Get("/conversations/{id}/messages", msgH.List)
		api.Post("/conversations/{id}/messages", msgH.Send)
		api.Patch("/messages/{id}", msgH.Edit)
		api.Delete("/messages/{id}", msgH.Delete)
		api.Patch("/conversations/{id}/ai-settings", consentH.UpdateAISettings)
		api.Get("/conversations/{id}/intelligence", intelH.GetConversation)
		api.Post("/conversations/{id}/intelligence/refresh", intelH.Refresh)
		api.Post("/e2ee/devices", e2eeH.RegisterDevice)
		api.Get("/e2ee/users/{id}/key-packages", e2eeH.ClaimKeyPackages)
		api.Get("/conversations/{id}/e2ee/state", e2eeH.GetState)
		api.Post("/conversations/{id}/e2ee/commits", e2eeH.SubmitCommit)
	})

	return &testEnv{pool: pool, q: q, router: r}
}

func (e *testEnv) createUserWithCookie(t *testing.T, username string) (pgtype.UUID, *http.Cookie) {
	t.Helper()
	ctx := context.Background()

	var uid pgtype.UUID
	err := e.pool.QueryRow(ctx, `
		INSERT INTO users (username, display_name, email)
		VALUES ($1, $2, $3)
		RETURNING id
	`, username, username, username+"@kubun.test").Scan(&uid)
	require.NoError(t, err)

	raw, hash, err := auth.GenerateToken()
	require.NoError(t, err)
	_, err = e.q.CreateSession(ctx, db.CreateSessionParams{
		UserID:    uid,
		TokenHash: hash,
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(24 * time.Hour), Valid: true},
	})
	require.NoError(t, err)

	return uid, &http.Cookie{Name: auth.SessionCookieName, Value: raw}
}

func doJSON(router http.Handler, method, path string, cookie *http.Cookie, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", testFrontendOrigin)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

type failIfCalledAI struct {
	called bool
}

func (f *failIfCalledAI) Summarize(context.Context, ai.SummarizeRequest) (*ai.IntelligencePayload, ai.UsageMetrics, error) {
	f.called = true
	return nil, ai.UsageMetrics{}, nil
}

func TestSecurityIDORAndE2EEIsolation(t *testing.T) {
	env := setupTestEnv(t)

	aliceID, aliceCookie := env.createUserWithCookie(t, "alice")
	bobID, bobCookie := env.createUserWithCookie(t, "bob")
	malloryID, malloryCookie := env.createUserWithCookie(t, "mallory")
	_ = aliceID

	// 1. CSRF check: evil origin is rejected on state-changing routes.
	csrfReq := httptest.NewRequest(http.MethodPost, "/api/v1/conversations", bytes.NewBufferString(`{"type":"direct","peer_id":"`+bobID.String()+`"}`))
	csrfReq.Header.Set("Content-Type", "application/json")
	csrfReq.Header.Set("Origin", "https://evil.example")
	csrfReq.AddCookie(aliceCookie)
	csrfRec := httptest.NewRecorder()
	env.router.ServeHTTP(csrfRec, csrfReq)
	require.Equal(t, http.StatusForbidden, csrfRec.Code)

	// 2. Direct conversation defaults to E2EE + AI disabled.
	dmRec := doJSON(env.router, http.MethodPost, "/api/v1/conversations", aliceCookie, map[string]any{
		"type":    "direct",
		"peer_id": bobID.String(),
	})
	require.Equal(t, http.StatusCreated, dmRec.Code)
	var dmResp struct {
		Conversation struct {
			ID             string `json:"id"`
			AIEnabled      bool   `json:"ai_enabled"`
			EncryptionMode string `json:"encryption_mode"`
		} `json:"conversation"`
	}
	require.NoError(t, json.Unmarshal(dmRec.Body.Bytes(), &dmResp))
	require.False(t, dmResp.Conversation.AIEnabled)
	require.Equal(t, "e2ee", dmResp.Conversation.EncryptionMode)

	// 3. Server rejects plaintext messages in an E2EE conversation (409 Conflict).
	plainRec := doJSON(env.router, http.MethodPost, "/api/v1/conversations/"+dmResp.Conversation.ID+"/messages", aliceCookie, map[string]any{
		"body": "accidental plaintext",
	})
	require.Equal(t, http.StatusConflict, plainRec.Code)

	// 4. Register Alice's E2EE device and send an encrypted message.
	devRec := doJSON(env.router, http.MethodPost, "/api/v1/e2ee/devices", aliceCookie, map[string]any{
		"device_label":     "Alice Browser",
		"identity_pub_key": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32)),
		"key_packages":     []string{base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 64))},
	})
	require.Equal(t, http.StatusCreated, devRec.Code)
	var devResp struct {
		Device struct {
			ID string `json:"id"`
		} `json:"device"`
	}
	require.NoError(t, json.Unmarshal(devRec.Body.Bytes(), &devResp))

	e2eeMsgRec := doJSON(env.router, http.MethodPost, "/api/v1/conversations/"+dmResp.Conversation.ID+"/messages", aliceCookie, map[string]any{
		"body":             base64.StdEncoding.EncodeToString([]byte("ciphertext-blob")),
		"encryption_mode":  "e2ee",
		"e2ee_epoch":       1,
		"sender_device_id": devResp.Device.ID,
	})
	require.Equal(t, http.StatusCreated, e2eeMsgRec.Code)
	var msgResp struct {
		Message struct {
			ID string `json:"id"`
		} `json:"message"`
	}
	require.NoError(t, json.Unmarshal(e2eeMsgRec.Body.Bytes(), &msgResp))

	// Verify 0 outbox jobs were created for E2EE message.
	var jobCount int
	err := env.pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM processing_jobs WHERE conversation_id = $1`, dmResp.Conversation.ID).Scan(&jobCount)
	require.NoError(t, err)
	require.Equal(t, 0, jobCount)

	// 5. Even if a job is manually injected for an E2EE conversation, Worker skips it without calling Gemini.
	_, err = env.pool.Exec(context.Background(), `
		INSERT INTO processing_jobs (job_type, conversation_id, idempotency_key, available_at)
		VALUES ('incremental_intelligence', $1, 'forced-test', now())
	`, dmResp.Conversation.ID)
	require.NoError(t, err)

	spyAI := &failIfCalledAI{}
	w := worker.New(worker.NewPGStore(env.pool), spyAI, nil, zap.NewNop(), worker.Config{Concurrency: 1})
	wCtx, wCancel := context.WithCancel(context.Background())
	w.Start(wCtx)
	require.Eventually(t, func() bool {
		var status string
		_ = env.pool.QueryRow(context.Background(), `SELECT status FROM processing_jobs WHERE conversation_id = $1 AND idempotency_key = 'forced-test'`, dmResp.Conversation.ID).Scan(&status)
		return status == "completed"
	}, 3*time.Second, 20*time.Millisecond)
	wCancel()
	w.Wait()
	require.False(t, spyAI.called, "AIProvider must NEVER be called for E2EE conversations")

	// 6. Mallory (non-member) IDOR checks across DM, messages, intelligence, and E2EE endpoints.
	require.Equal(t, http.StatusNotFound, doJSON(env.router, http.MethodGet, "/api/v1/conversations/"+dmResp.Conversation.ID, malloryCookie, nil).Code)
	require.Equal(t, http.StatusNotFound, doJSON(env.router, http.MethodGet, "/api/v1/conversations/"+dmResp.Conversation.ID+"/messages", malloryCookie, nil).Code)
	require.Equal(t, http.StatusNotFound, doJSON(env.router, http.MethodGet, "/api/v1/conversations/"+dmResp.Conversation.ID+"/intelligence", malloryCookie, nil).Code)
	require.Equal(t, http.StatusNotFound, doJSON(env.router, http.MethodGet, "/api/v1/conversations/"+dmResp.Conversation.ID+"/e2ee/state", malloryCookie, nil).Code)
	require.Equal(t, http.StatusForbidden, doJSON(env.router, http.MethodGet, "/api/v1/e2ee/users/"+aliceID.String()+"/key-packages", malloryCookie, nil).Code)

	// Bob (member, non-sender) cannot edit/delete Alice's message.
	require.Equal(t, http.StatusForbidden, doJSON(env.router, http.MethodPatch, "/api/v1/messages/"+msgResp.Message.ID, bobCookie, map[string]any{"body": "tamper"}).Code)
	require.Equal(t, http.StatusForbidden, doJSON(env.router, http.MethodDelete, "/api/v1/messages/"+msgResp.Message.ID, bobCookie, nil).Code)

	// 7. Cross-conversation reply injection is blocked by composite FK.
	grpRec := doJSON(env.router, http.MethodPost, "/api/v1/conversations", aliceCookie, map[string]any{
		"type":       "group",
		"name":       "Study Group",
		"member_ids": []string{malloryID.String()},
	})
	require.Equal(t, http.StatusCreated, grpRec.Code)
	var grpResp struct {
		Conversation struct {
			ID string `json:"id"`
		} `json:"conversation"`
	}
	require.NoError(t, json.Unmarshal(grpRec.Body.Bytes(), &grpResp))

	crossReplyRec := doJSON(env.router, http.MethodPost, "/api/v1/conversations/"+grpResp.Conversation.ID+"/messages", aliceCookie, map[string]any{
		"body":                "cross-chat reply attempt",
		"reply_to_message_id": msgResp.Message.ID,
	})
	require.Equal(t, http.StatusBadRequest, crossReplyRec.Code)

	// 8. WebSocket auth + CSWSH origin rejection.
	unauthWS := httptest.NewRecorder()
	env.router.ServeHTTP(unauthWS, httptest.NewRequest(http.MethodGet, "/api/v1/ws", nil))
	require.Equal(t, http.StatusUnauthorized, unauthWS.Code)

	evilWSReq := httptest.NewRequest(http.MethodGet, "/api/v1/ws", nil)
	evilWSReq.AddCookie(aliceCookie)
	evilWSReq.Header.Set("Origin", "https://evil.example")
	evilWSRec := httptest.NewRecorder()
	env.router.ServeHTTP(evilWSRec, evilWSReq)
	require.NotEqual(t, http.StatusSwitchingProtocols, evilWSRec.Code)
}
