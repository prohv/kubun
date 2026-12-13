package consent

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kubun/kubun/backend/internal/platform/db"
)

var (
	ErrNotMember    = errors.New("not a member of conversation")
	ErrForbidden    = errors.New("insufficient role to change AI settings")
	ErrE2EEConflict = errors.New("cannot enable AI on an end-to-end encrypted conversation")
)

// Store defines transactional persistence for conversation AI settings and consent.
type Store interface {
	GetAISettings(ctx context.Context, convID, userID pgtype.UUID) (db.GetConversationAISettingsRow, error)
	UpdateAIEnabled(ctx context.Context, convID, userID pgtype.UUID, enabled bool) (db.UpdateConversationAIEnabledRow, []pgtype.UUID, error)
	RecordConsent(ctx context.Context, convID, userID pgtype.UUID, status string, consentVersion int32) (db.GetConversationAISettingsRow, []pgtype.UUID, error)
}

// PGStore implements Store backed by PostgreSQL.
type PGStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

// NewPGStore creates a PostgreSQL-backed consent Store.
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{pool: pool, queries: db.New(pool)}
}

func (s *PGStore) GetAISettings(ctx context.Context, convID, userID pgtype.UUID) (db.GetConversationAISettingsRow, error) {
	row, err := s.queries.GetConversationAISettings(ctx, db.GetConversationAISettingsParams{
		ID:     convID,
		UserID: userID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, ErrNotMember
	}
	return row, err
}

func (s *PGStore) UpdateAIEnabled(ctx context.Context, convID, userID pgtype.UUID, enabled bool) (db.UpdateConversationAIEnabledRow, []pgtype.UUID, error) {
	settings, err := s.GetAISettings(ctx, convID, userID)
	if err != nil {
		return db.UpdateConversationAIEnabledRow{}, nil, err
	}
	if settings.EncryptionMode == "e2ee" {
		return db.UpdateConversationAIEnabledRow{}, nil, ErrE2EEConflict
	}
	if settings.Type == "group" && settings.ViewerRole != "owner" && settings.ViewerRole != "admin" {
		return db.UpdateConversationAIEnabledRow{}, nil, ErrForbidden
	}

	updated, err := s.queries.UpdateConversationAIEnabled(ctx, db.UpdateConversationAIEnabledParams{
		ID:        convID,
		UserID:    userID,
		AiEnabled: enabled,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.UpdateConversationAIEnabledRow{}, nil, ErrForbidden
		}
		return db.UpdateConversationAIEnabledRow{}, nil, err
	}

	memberIDs, err := s.queries.ListActiveMemberIDs(ctx, convID)
	if err != nil {
		return updated, nil, err
	}
	return updated, memberIDs, nil
}

func (s *PGStore) RecordConsent(ctx context.Context, convID, userID pgtype.UUID, status string, consentVersion int32) (db.GetConversationAISettingsRow, []pgtype.UUID, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return db.GetConversationAISettingsRow{}, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := s.queries.WithTx(tx)
	if _, err := qtx.UpdateMemberConsent(ctx, db.UpdateMemberConsentParams{
		ConversationID: convID,
		UserID:         userID,
		ConsentStatus:  status,
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.GetConversationAISettingsRow{}, nil, ErrNotMember
		}
		return db.GetConversationAISettingsRow{}, nil, err
	}

	if _, err := qtx.InsertConsentRecord(ctx, db.InsertConsentRecordParams{
		ConversationID: convID,
		UserID:         userID,
		ConsentVersion: consentVersion,
		Status:         status,
	}); err != nil {
		return db.GetConversationAISettingsRow{}, nil, err
	}

	// Fail-closed: if either participant revokes consent in a DM, disable AI on the conversation.
	if status == "revoked" {
		if _, err := tx.Exec(ctx, `
			UPDATE conversations
			SET ai_enabled = FALSE, updated_at = now()
			WHERE id = $1 AND type = 'direct' AND ai_enabled = TRUE
		`, convID); err != nil {
			return db.GetConversationAISettingsRow{}, nil, err
		}
	}

	settings, err := qtx.GetConversationAISettings(ctx, db.GetConversationAISettingsParams{
		ID:     convID,
		UserID: userID,
	})
	if err != nil {
		return db.GetConversationAISettingsRow{}, nil, err
	}

	memberIDs, err := qtx.ListActiveMemberIDs(ctx, convID)
	if err != nil {
		return db.GetConversationAISettingsRow{}, nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return db.GetConversationAISettingsRow{}, nil, err
	}
	return settings, memberIDs, nil
}
