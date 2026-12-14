package e2ee

import (
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/auth"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/kubun/kubun/backend/internal/platform/httpx"
	"go.uber.org/zap"
)

const (
	minIdentityKeyBytes = 32
	maxIdentityKeyBytes = 4096
	minKeyPackageBytes  = 32
	maxKeyPackageBytes  = 16384
	maxCommitBytes      = 262144
)

// Broadcaster delivers real-time E2EE MLS commit events to connected members.
type Broadcaster interface {
	BroadcastToUsers(userIDs []pgtype.UUID, event any)
}

// Handler serves zero-knowledge E2EE device, key-package, and commit endpoints.
type Handler struct {
	store       Store
	broadcaster Broadcaster
	log         *zap.Logger
}

// NewHandler creates an E2EE Handler.
func NewHandler(store Store, broadcaster Broadcaster, log *zap.Logger) *Handler {
	return &Handler{store: store, broadcaster: broadcaster, log: log}
}

type registerDeviceRequest struct {
	DeviceLabel    string   `json:"device_label"`
	IdentityPubKey string   `json:"identity_pub_key" validate:"required"`
	KeyPackages    []string `json:"key_packages" validate:"required,min=1"`
}

type deviceResponse struct {
	ID             string `json:"id"`
	DeviceLabel    string `json:"device_label"`
	IdentityPubKey string `json:"identity_pub_key"`
	CreatedAt      string `json:"created_at"`
	LastSeenAt     string `json:"last_seen_at"`
}

type commitResponse struct {
	ID             string  `json:"id"`
	ConversationID string  `json:"conversation_id"`
	SenderDeviceID string  `json:"sender_device_id"`
	Epoch          int64   `json:"epoch"`
	CommitPayload  string  `json:"commit_payload"`
	WelcomePayload *string `json:"welcome_payload,omitempty"`
	CreatedAt      string  `json:"created_at"`
}

// RegisterDevice registers a client device public identity key and initial KeyPackages.
func (h *Handler) RegisterDevice(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var req registerDeviceRequest
	if err := httpx.DecodeAndValidate(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	label := strings.TrimSpace(req.DeviceLabel)
	if len(label) > 64 {
		httpx.WriteError(w, http.StatusBadRequest, "device_label must be <= 64 characters")
		return
	}

	idKey, err := decodeBase64Bounded(req.IdentityPubKey, minIdentityKeyBytes, maxIdentityKeyBytes)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid identity_pub_key")
		return
	}

	kps, err := decodeKeyPackages(req.KeyPackages)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	dev, err := h.store.RegisterDevice(r.Context(), u.UserID, label, idKey, kps)
	if err != nil {
		h.log.Error("failed to register e2ee device", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to register device")
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"device": toDeviceResponse(dev)})
}

// ListDevices returns the authenticated user's active devices.
func (h *Handler) ListDevices(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	devs, err := h.store.ListMyDevices(r.Context(), u.UserID)
	if err != nil {
		h.log.Error("failed to list devices", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to list devices")
		return
	}

	out := make([]deviceResponse, 0, len(devs))
	for _, d := range devs {
		out = append(out, toDeviceResponse(d))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"devices": out})
}

// RevokeDevice revokes one of the authenticated user's devices.
func (h *Handler) RevokeDevice(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	deviceID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid device id")
		return
	}

	if err := h.store.RevokeDevice(r.Context(), deviceID, u.UserID); err != nil {
		if errors.Is(err, ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "device not found")
			return
		}
		h.log.Error("failed to revoke device", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to revoke device")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

type uploadKeyPackagesRequest struct {
	KeyPackages []string `json:"key_packages" validate:"required,min=1"`
}

// UploadKeyPackages tops up unconsumed KeyPackages for an active device.
func (h *Handler) UploadKeyPackages(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	deviceID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid device id")
		return
	}

	var req uploadKeyPackagesRequest
	if err := httpx.DecodeAndValidate(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	kps, err := decodeKeyPackages(req.KeyPackages)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	count, err := h.store.UploadKeyPackages(r.Context(), u.UserID, deviceID, kps)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidDevice):
			httpx.WriteError(w, http.StatusNotFound, "device not found")
		case errors.Is(err, ErrTooManyKeyPackages):
			httpx.WriteError(w, http.StatusConflict, err.Error())
		default:
			h.log.Error("failed to upload key packages", zap.Error(err))
			httpx.WriteError(w, http.StatusInternalServerError, "failed to upload key packages")
		}
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, map[string]int64{"available_count": count})
}

// ClaimKeyPackages atomically claims one KeyPackage per active device of a conversation peer.
func (h *Handler) ClaimKeyPackages(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	targetUserID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid user id")
		return
	}

	rows, err := h.store.ClaimUserKeyPackages(r.Context(), u.UserID, targetUserID)
	if err != nil {
		if errors.Is(err, ErrForbidden) {
			httpx.WriteError(w, http.StatusForbidden, "must share an active conversation to claim key packages")
			return
		}
		h.log.Error("failed to claim key packages", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to claim key packages")
		return
	}

	out := make([]map[string]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]string{
			"id":          row.ID.String(),
			"user_id":     row.UserID.String(),
			"device_id":   row.DeviceID.String(),
			"key_package": base64.StdEncoding.EncodeToString(row.KeyPackage),
		})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"key_packages": out})
}

// GetState returns the current E2EE epoch and MLS commits since `since_epoch`.
func (h *Handler) GetState(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	convID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid conversation id")
		return
	}

	var sinceEpoch int64
	if raw := strings.TrimSpace(r.URL.Query().Get("since_epoch")); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 0 {
			httpx.WriteError(w, http.StatusBadRequest, "invalid since_epoch")
			return
		}
		sinceEpoch = v
	}

	state, err := h.store.GetConversationState(r.Context(), convID, u.UserID, sinceEpoch)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "conversation not found")
			return
		}
		h.log.Error("failed to get e2ee state", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to load e2ee state")
		return
	}

	commits := make([]commitResponse, 0, len(state.Commits))
	for _, c := range state.Commits {
		commits = append(commits, toCommitResponse(c))
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"conversation_id": state.ConversationID.String(),
		"encryption_mode": state.EncryptionMode,
		"current_epoch":   state.CurrentEpoch,
		"commits":         commits,
	})
}

type submitCommitRequest struct {
	SenderDeviceID string  `json:"sender_device_id" validate:"required"`
	ExpectedEpoch  int64   `json:"expected_epoch" validate:"min=0"`
	CommitPayload  string  `json:"commit_payload" validate:"required"`
	WelcomePayload *string `json:"welcome_payload"`
}

// SubmitCommit atomically advances the conversation's MLS epoch and broadcasts the commit.
func (h *Handler) SubmitCommit(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	convID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid conversation id")
		return
	}

	var req submitCommitRequest
	if err := httpx.DecodeAndValidate(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	senderDeviceID, err := parseUUID(req.SenderDeviceID)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid sender_device_id")
		return
	}

	commitBytes, err := decodeBase64Bounded(req.CommitPayload, 1, maxCommitBytes)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid commit_payload")
		return
	}

	var welcomeBytes []byte
	if req.WelcomePayload != nil && strings.TrimSpace(*req.WelcomePayload) != "" {
		welcomeBytes, err = decodeBase64Bounded(*req.WelcomePayload, 1, maxCommitBytes)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid welcome_payload")
			return
		}
	}

	commit, memberIDs, err := h.store.SubmitCommit(r.Context(), convID, u.UserID, senderDeviceID, req.ExpectedEpoch, commitBytes, welcomeBytes)
	if err != nil {
		switch {
		case errors.Is(err, ErrNotFound):
			httpx.WriteError(w, http.StatusNotFound, "conversation not found")
		case errors.Is(err, ErrNotE2EEConversation):
			httpx.WriteError(w, http.StatusConflict, err.Error())
		case errors.Is(err, ErrInvalidDevice):
			httpx.WriteError(w, http.StatusForbidden, "invalid or revoked sender device")
		case errors.Is(err, ErrEpochConflict):
			httpx.WriteError(w, http.StatusConflict, "epoch conflict: fetch latest commits and retry")
		default:
			h.log.Error("failed to submit e2ee commit", zap.Error(err))
			httpx.WriteError(w, http.StatusInternalServerError, "failed to submit e2ee commit")
		}
		return
	}

	resp := toCommitResponse(commit)
	if h.broadcaster != nil {
		h.broadcaster.BroadcastToUsers(memberIDs, map[string]any{
			"type":    "e2ee.commit",
			"payload": resp,
		})
	}

	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"commit": resp})
}

func decodeBase64Bounded(raw string, minBytes, maxBytes int) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil {
		return nil, err
	}
	if len(b) < minBytes || len(b) > maxBytes {
		return nil, errors.New("payload out of bounds")
	}
	return b, nil
}

func decodeKeyPackages(rawList []string) ([][]byte, error) {
	if len(rawList) == 0 || len(rawList) > MaxKeyPackagesPerBatch {
		return nil, errors.New("key_packages must contain between 1 and 50 entries")
	}
	out := make([][]byte, 0, len(rawList))
	for _, raw := range rawList {
		b, err := decodeBase64Bounded(raw, minKeyPackageBytes, maxKeyPackageBytes)
		if err != nil {
			return nil, errors.New("invalid key_package entry")
		}
		out = append(out, b)
	}
	return out, nil
}

func parseUUID(raw string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if err := id.Scan(strings.TrimSpace(raw)); err != nil || !id.Valid {
		return pgtype.UUID{}, errors.New("invalid uuid")
	}
	return id, nil
}

func toDeviceResponse(d db.UserDevice) deviceResponse {
	return deviceResponse{
		ID:             d.ID.String(),
		DeviceLabel:    d.DeviceLabel,
		IdentityPubKey: base64.StdEncoding.EncodeToString(d.IdentityPubKey),
		CreatedAt:      d.CreatedAt.Time.UTC().Format("2006-01-02T15:04:05Z07:00"),
		LastSeenAt:     d.LastSeenAt.Time.UTC().Format("2006-01-02T15:04:05Z07:00"),
	}
}

func toCommitResponse(c db.E2eeCommit) commitResponse {
	var welcome *string
	if len(c.WelcomePayload) > 0 {
		s := base64.StdEncoding.EncodeToString(c.WelcomePayload)
		welcome = &s
	}
	return commitResponse{
		ID:             c.ID.String(),
		ConversationID: c.ConversationID.String(),
		SenderDeviceID: c.SenderDeviceID.String(),
		Epoch:          c.Epoch,
		CommitPayload:  base64.StdEncoding.EncodeToString(c.CommitPayload),
		WelcomePayload: welcome,
		CreatedAt:      c.CreatedAt.Time.UTC().Format("2006-01-02T15:04:05Z07:00"),
	}
}
