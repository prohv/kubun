package conversations

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kubun/kubun/backend/internal/platform/db"
)

var (
	ErrUserNotFound       = errors.New("target user not found")
	ErrConversationAccess = errors.New("conversation not found")
	ErrForbidden          = errors.New("forbidden")
	ErrInvalidAction      = errors.New("invalid action")
)

// Store abstracts conversation and membership persistence for testing.
type Store interface {
	ListUserConversations(ctx context.Context, userID pgtype.UUID) ([]db.ListUserConversationsRow, error)
	GetConversationForMember(ctx context.Context, conversationID, userID pgtype.UUID) (db.GetConversationForMemberRow, error)
	CreateDirectConversation(ctx context.Context, creatorID, peerID pgtype.UUID) (db.Conversation, error)
	CreateGroupConversation(ctx context.Context, creatorID pgtype.UUID, name, avatarURL string, memberIDs []pgtype.UUID) (db.Conversation, error)
	UpdateConversation(ctx context.Context, conversationID pgtype.UUID, name, avatarURL string) (db.Conversation, error)

	GetActiveMember(ctx context.Context, conversationID, userID pgtype.UUID) (db.GetActiveMemberRow, error)
	ListConversationMembers(ctx context.Context, conversationID pgtype.UUID) ([]db.ListConversationMembersRow, error)
	AddGroupMember(ctx context.Context, conversationID, targetUserID pgtype.UUID) error
	UpdateMemberRole(ctx context.Context, conversationID, targetUserID pgtype.UUID, role string) error
	RemoveMember(ctx context.Context, conversationID, targetUserID pgtype.UUID, isSelfLeave bool) error
}

// PGStore implements Store using pgxpool and sqlc.
type PGStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

// NewPGStore constructs a PostgreSQL-backed conversation Store.
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{pool: pool, queries: db.New(pool)}
}

func (s *PGStore) ListUserConversations(ctx context.Context, userID pgtype.UUID) ([]db.ListUserConversationsRow, error) {
	return s.queries.ListUserConversations(ctx, userID)
}

func (s *PGStore) GetConversationForMember(ctx context.Context, conversationID, userID pgtype.UUID) (db.GetConversationForMemberRow, error) {
	return s.queries.GetConversationForMember(ctx, db.GetConversationForMemberParams{
		ID:     conversationID,
		UserID: userID,
	})
}

func (s *PGStore) CreateDirectConversation(ctx context.Context, creatorID, peerID pgtype.UUID) (db.Conversation, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return db.Conversation{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := s.queries.WithTx(tx)

	existing, err := q.FindDirectConversation(ctx, db.FindDirectConversationParams{
		UserA: creatorID,
		UserB: peerID,
	})
	if err == nil {
		if err := tx.Commit(ctx); err != nil {
			return db.Conversation{}, err
		}
		return existing, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return db.Conversation{}, err
	}

	if _, err := q.GetUserByID(ctx, peerID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.Conversation{}, ErrUserNotFound
		}
		return db.Conversation{}, err
	}

	conv, err := q.CreateConversation(ctx, db.CreateConversationParams{
		Type:           "direct",
		Name:           "",
		AvatarUrl:      "",
		CreatedBy:      creatorID,
		AiEnabled:      false,
		EncryptionMode: "server_managed",
	})
	if err != nil {
		return db.Conversation{}, err
	}

	for _, uid := range []pgtype.UUID{creatorID, peerID} {
		if err := q.AddConversationMember(ctx, db.AddConversationMemberParams{
			ConversationID: conv.ID,
			UserID:         uid,
			Role:           "member",
			ConsentStatus:  "pending",
		}); err != nil {
			return db.Conversation{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return db.Conversation{}, err
	}
	return conv, nil
}

func (s *PGStore) CreateGroupConversation(ctx context.Context, creatorID pgtype.UUID, name, avatarURL string, memberIDs []pgtype.UUID) (db.Conversation, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return db.Conversation{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := s.queries.WithTx(tx)

	conv, err := q.CreateConversation(ctx, db.CreateConversationParams{
		Type:           "group",
		Name:           name,
		AvatarUrl:      avatarURL,
		CreatedBy:      creatorID,
		AiEnabled:      true,
		EncryptionMode: "server_managed",
	})
	if err != nil {
		return db.Conversation{}, err
	}

	if err := q.AddConversationMember(ctx, db.AddConversationMemberParams{
		ConversationID: conv.ID,
		UserID:         creatorID,
		Role:           "owner",
		ConsentStatus:  "granted",
	}); err != nil {
		return db.Conversation{}, err
	}

	for _, uid := range memberIDs {
		if uid == creatorID {
			continue
		}
		if _, err := q.GetUserByID(ctx, uid); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return db.Conversation{}, ErrUserNotFound
			}
			return db.Conversation{}, err
		}
		if err := q.AddConversationMember(ctx, db.AddConversationMemberParams{
			ConversationID: conv.ID,
			UserID:         uid,
			Role:           "member",
			ConsentStatus:  "pending",
		}); err != nil {
			return db.Conversation{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return db.Conversation{}, err
	}
	return conv, nil
}

func (s *PGStore) UpdateConversation(ctx context.Context, conversationID pgtype.UUID, name, avatarURL string) (db.Conversation, error) {
	return s.queries.UpdateConversation(ctx, db.UpdateConversationParams{
		ID:        conversationID,
		Name:      name,
		AvatarUrl: avatarURL,
	})
}

func (s *PGStore) GetActiveMember(ctx context.Context, conversationID, userID pgtype.UUID) (db.GetActiveMemberRow, error) {
	return s.queries.GetActiveMember(ctx, db.GetActiveMemberParams{
		ConversationID: conversationID,
		UserID:         userID,
	})
}

func (s *PGStore) ListConversationMembers(ctx context.Context, conversationID pgtype.UUID) ([]db.ListConversationMembersRow, error) {
	return s.queries.ListConversationMembers(ctx, conversationID)
}

func (s *PGStore) AddGroupMember(ctx context.Context, conversationID, targetUserID pgtype.UUID) error {
	if _, err := s.queries.GetUserByID(ctx, targetUserID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUserNotFound
		}
		return err
	}
	return s.queries.AddConversationMember(ctx, db.AddConversationMemberParams{
		ConversationID: conversationID,
		UserID:         targetUserID,
		Role:           "member",
		ConsentStatus:  "pending",
	})
}

func (s *PGStore) UpdateMemberRole(ctx context.Context, conversationID, targetUserID pgtype.UUID, role string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := s.queries.WithTx(tx)
	target, err := q.GetActiveMember(ctx, db.GetActiveMemberParams{
		ConversationID: conversationID,
		UserID:         targetUserID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUserNotFound
		}
		return err
	}

	if target.Role == "owner" && role != "owner" {
		owners, err := q.CountActiveOwners(ctx, conversationID)
		if err != nil {
			return err
		}
		if owners <= 1 {
			return ErrInvalidAction
		}
	}

	if _, err := q.UpdateMemberRole(ctx, db.UpdateMemberRoleParams{
		ConversationID: conversationID,
		UserID:         targetUserID,
		Role:           role,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PGStore) RemoveMember(ctx context.Context, conversationID, targetUserID pgtype.UUID, isSelfLeave bool) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := s.queries.WithTx(tx)
	target, err := q.GetActiveMember(ctx, db.GetActiveMemberParams{
		ConversationID: conversationID,
		UserID:         targetUserID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUserNotFound
		}
		return err
	}

	if target.Role == "owner" {
		if !isSelfLeave {
			return ErrForbidden
		}
		owners, err := q.CountActiveOwners(ctx, conversationID)
		if err != nil {
			return err
		}
		members, err := q.CountActiveMembers(ctx, conversationID)
		if err != nil {
			return err
		}
		if owners <= 1 && members > 1 {
			return ErrInvalidAction
		}
	}

	if _, err := q.RemoveConversationMember(ctx, db.RemoveConversationMemberParams{
		ConversationID: conversationID,
		UserID:         targetUserID,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
