package e2ee

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/auth"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type fakeStore struct {
	claimErr   error
	commitErr  error
	commitResp db.E2eeCommit
	members    []pgtype.UUID
}

func (f *fakeStore) RegisterDevice(_ context.Context, userID pgtype.UUID, label string, idKey []byte, _ [][]byte) (db.UserDevice, error) {
	var id pgtype.UUID
	_ = id.Scan("11111111-1111-1111-1111-111111111111")
	now := pgtype.Timestamptz{Time: time.Now(), Valid: true}
	return db.UserDevice{ID: id, UserID: userID, DeviceLabel: label, IdentityPubKey: idKey, CreatedAt: now, LastSeenAt: now}, nil
}

func (f *fakeStore) ListMyDevices(context.Context, pgtype.UUID) ([]db.UserDevice, error) {
	return nil, nil
}
func (f *fakeStore) RevokeDevice(context.Context, pgtype.UUID, pgtype.UUID) error { return nil }
func (f *fakeStore) UploadKeyPackages(context.Context, pgtype.UUID, pgtype.UUID, [][]byte) (int64, error) {
	return 10, nil
}
func (f *fakeStore) ClaimUserKeyPackages(context.Context, pgtype.UUID, pgtype.UUID) ([]db.ClaimKeyPackagesForUserRow, error) {
	return nil, f.claimErr
}
func (f *fakeStore) GetConversationState(context.Context, pgtype.UUID, pgtype.UUID, int64) (ConversationState, error) {
	return ConversationState{}, nil
}
func (f *fakeStore) SubmitCommit(context.Context, pgtype.UUID, pgtype.UUID, pgtype.UUID, int64, []byte, []byte) (db.E2eeCommit, []pgtype.UUID, error) {
	if f.commitErr != nil {
		return db.E2eeCommit{}, nil, f.commitErr
	}
	return f.commitResp, f.members, nil
}

type fakeBroadcaster struct {
	events []any
}

func (b *fakeBroadcaster) BroadcastToUsers(_ []pgtype.UUID, ev any) {
	b.events = append(b.events, ev)
}

func withAuthUser(req *http.Request, userID string) *http.Request {
	var uid pgtype.UUID
	_ = uid.Scan(userID)
	ctx := auth.ContextWithUser(req.Context(), auth.SessionUser{UserID: uid, Username: "alice"})
	return req.WithContext(ctx)
}

func TestE2EEHandlers(t *testing.T) {
	t.Run("rejects short identity key on device registration", func(t *testing.T) {
		h := NewHandler(&fakeStore{}, nil, zap.NewNop())
		body, _ := json.Marshal(map[string]any{
			"device_label":     "Chrome",
			"identity_pub_key": base64.StdEncoding.EncodeToString([]byte("short")),
			"key_packages":     []string{base64.StdEncoding.EncodeToString(make([]byte, 64))},
		})
		req := withAuthUser(httptest.NewRequest(http.MethodPost, "/e2ee/devices", bytes.NewReader(body)), "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")
		rec := httptest.NewRecorder()
		h.RegisterDevice(rec, req)
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("forbids claiming key packages for non-shared user", func(t *testing.T) {
		h := NewHandler(&fakeStore{claimErr: ErrForbidden}, nil, zap.NewNop())
		r := chi.NewRouter()
		r.Get("/e2ee/users/{id}/key-packages", h.ClaimKeyPackages)

		req := withAuthUser(httptest.NewRequest(http.MethodGet, "/e2ee/users/bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb/key-packages", nil), "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		require.Equal(t, http.StatusForbidden, rec.Code)
	})

	t.Run("returns 409 on epoch conflict and broadcasts on success", func(t *testing.T) {
		r := chi.NewRouter()
		hConflict := NewHandler(&fakeStore{commitErr: ErrEpochConflict}, nil, zap.NewNop())
		r.Post("/conversations/{id}/e2ee/commits", hConflict.SubmitCommit)

		payload, _ := json.Marshal(map[string]any{
			"sender_device_id": "11111111-1111-1111-1111-111111111111",
			"expected_epoch":   0,
			"commit_payload":   base64.StdEncoding.EncodeToString([]byte("commit-bytes")),
		})
		req := withAuthUser(httptest.NewRequest(http.MethodPost, "/conversations/22222222-2222-2222-2222-222222222222/e2ee/commits", bytes.NewReader(payload)), "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		require.Equal(t, http.StatusConflict, rec.Code)

		var cid, did, convID pgtype.UUID
		_ = cid.Scan("33333333-3333-3333-3333-333333333333")
		_ = did.Scan("11111111-1111-1111-1111-111111111111")
		_ = convID.Scan("22222222-2222-2222-2222-222222222222")
		bc := &fakeBroadcaster{}
		hOK := NewHandler(&fakeStore{
			commitResp: db.E2eeCommit{
				ID: cid, ConversationID: convID, SenderDeviceID: did, Epoch: 1,
				CommitPayload: []byte("commit-bytes"),
				CreatedAt:     pgtype.Timestamptz{Time: time.Now(), Valid: true},
			},
			members: []pgtype.UUID{convID},
		}, bc, zap.NewNop())
		r2 := chi.NewRouter()
		r2.Post("/conversations/{id}/e2ee/commits", hOK.SubmitCommit)

		req2 := withAuthUser(httptest.NewRequest(http.MethodPost, "/conversations/22222222-2222-2222-2222-222222222222/e2ee/commits", bytes.NewReader(payload)), "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")
		rec2 := httptest.NewRecorder()
		r2.ServeHTTP(rec2, req2)
		require.Equal(t, http.StatusCreated, rec2.Code)
		require.Len(t, bc.events, 1)
	})
}
