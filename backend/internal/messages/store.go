package messages

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kubun/kubun/backend/internal/platform/db"
)

var (
	ErrNotFound       = errors.New("not found")
	ErrForbidden      = errors.New("forbidden")
	ErrInvalidReplyTo = errors.New("invalid reply_to_message_id")
	ErrAlreadyDeleted = errors.New("message already deleted")
)

// Store abstracts message and read-state persistence for testing.
type Store interface {
	ListMessages(ctx context.Context, conversationID, userID pgtype.UUID, beforeSeq int64) ([]db.ListMessagesBeforeRow, error)
	SendMessage(ctx context.Context, conversationID, senderID pgtype.UUID, body string, replyTo pgtype.UUID) (db.Message, []pgtype.UUID, error)
	EditMessage(ctx context.Context, messageID, actorID pgtype.UUID, body string) (db.Message, []pgtype.UUID, error)
	DeleteMessage(ctx context.Context, messageID, actorID pgtype.UUID) (db.Message, []pgtype.UUID, error)
	MarkRead(ctx context.Context, conversationID, userID, messageID pgtype.UUID) (int64, error)
	GetUnread(ctx context.Context, conversationID, userID pgtype.UUID) (db.GetConversationUnreadRow, error)
}

// PGStore implements Store using pgxpool and sqlc.
type PGStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

// NewPGStore constructs a PostgreSQL-backed message Store.
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{pool: pool, queries: db.New(pool)}
}

func (s *PGStore) ListMessages(ctx context.Context, conversationID, userID pgtype.UUID, beforeSeq int64) ([]db.ListMessagesBeforeRow, error) {
	if _, err := s.queries.GetConversationForMember(ctx, db.GetConversationForMemberParams{
		ID:     conversationID,
		UserID: userID,
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	return s.queries.ListMessagesBefore(ctx, db.ListMessagesBeforeParams{
		ConversationID: conversationID,
		BeforeSeq:      beforeSeq,
	})
}

func (s *PGStore) SendMessage(ctx context.Context, conversationID, senderID pgtype.UUID, body string, replyTo pgtype.UUID) (db.Message, []pgtype.UUID, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return db.Message{}, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := s.queries.WithTx(tx)

	if _, err := q.GetConversationForMember(ctx, db.GetConversationForMemberParams{
		ID:     conversationID,
		UserID: senderID,
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.Message{}, nil, ErrNotFound
		}
		return db.Message{}, nil, err
	}

	seq, err := q.NextConversationSequence(ctx, conversationID)
	if err != nil {
		return db.Message{}, nil, err
	}

	msg, err := q.InsertMessage(ctx, db.InsertMessageParams{
		ConversationID:   conversationID,
		SenderID:         senderID,
		SequenceNumber:   seq,
		MessageType:      "text",
		Body:             body,
		ReplyToMessageID: replyTo,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return db.Message{}, nil, ErrInvalidReplyTo
		}
		return db.Message{}, nil, err
	}

	if err := q.AdvanceReadCursor(ctx, db.AdvanceReadCursorParams{
		ConversationID: conversationID,
		UserID:         senderID,
		MessageID:      msg.ID,
		TargetSeq:      msg.SequenceNumber,
	}); err != nil {
		return db.Message{}, nil, err
	}

	memberIDs, err := q.ListActiveMemberIDs(ctx, conversationID)
	if err != nil {
		return db.Message{}, nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return db.Message{}, nil, err
	}
	return msg, memberIDs, nil
}

func (s *PGStore) EditMessage(ctx context.Context, messageID, actorID pgtype.UUID, body string) (db.Message, []pgtype.UUID, error) {
	existing, err := s.queries.GetMessageForMember(ctx, db.GetMessageForMemberParams{
		ID:     messageID,
		UserID: actorID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.Message{}, nil, ErrNotFound
		}
		return db.Message{}, nil, err
	}
	if existing.SenderID != actorID {
		return db.Message{}, nil, ErrForbidden
	}
	if existing.DeletedAt.Valid {
		return db.Message{}, nil, ErrAlreadyDeleted
	}

	updated, err := s.queries.UpdateMessageBody(ctx, db.UpdateMessageBodyParams{
		ID:   messageID,
		Body: body,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.Message{}, nil, ErrAlreadyDeleted
		}
		return db.Message{}, nil, err
	}

	memberIDs, err := s.queries.ListActiveMemberIDs(ctx, updated.ConversationID)
	if err != nil {
		return db.Message{}, nil, err
	}
	return updated, memberIDs, nil
}

func (s *PGStore) DeleteMessage(ctx context.Context, messageID, actorID pgtype.UUID) (db.Message, []pgtype.UUID, error) {
	existing, err := s.queries.GetMessageForMember(ctx, db.GetMessageForMemberParams{
		ID:     messageID,
		UserID: actorID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.Message{}, nil, ErrNotFound
		}
		return db.Message{}, nil, err
	}
	if existing.SenderID != actorID {
		return db.Message{}, nil, ErrForbidden
	}
	if existing.DeletedAt.Valid {
		return db.Message{}, nil, ErrAlreadyDeleted
	}

	deleted, err := s.queries.SoftDeleteMessage(ctx, messageID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.Message{}, nil, ErrAlreadyDeleted
		}
		return db.Message{}, nil, err
	}

	memberIDs, err := s.queries.ListActiveMemberIDs(ctx, deleted.ConversationID)
	if err != nil {
		return db.Message{}, nil, err
	}
	return deleted, memberIDs, nil
}

func (s *PGStore) MarkRead(ctx context.Context, conversationID, userID, messageID pgtype.UUID) (int64, error) {
	if _, err := s.queries.GetConversationForMember(ctx, db.GetConversationForMemberParams{
		ID:     conversationID,
		UserID: userID,
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, err
	}

	var targetID pgtype.UUID
	var targetSeq int64
	if !messageID.Valid {
		latest, err := s.queries.GetLatestMessageInConversation(ctx, conversationID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return 0, nil
			}
			return 0, err
		}
		targetID = latest.ID
		targetSeq = latest.SequenceNumber
	} else {
		row, err := s.queries.GetMessageSequenceInConversation(ctx, db.GetMessageSequenceInConversationParams{
			ID:             messageID,
			ConversationID: conversationID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return 0, ErrNotFound
			}
			return 0, err
		}
		targetID = row.ID
		targetSeq = row.SequenceNumber
	}

	if err := s.queries.AdvanceReadCursor(ctx, db.AdvanceReadCursorParams{
		ConversationID: conversationID,
		UserID:         userID,
		MessageID:      targetID,
		TargetSeq:      targetSeq,
	}); err != nil {
		return 0, err
	}

	unread, err := s.queries.GetConversationUnread(ctx, db.GetConversationUnreadParams{
		ID:     conversationID,
		UserID: userID,
	})
	if err != nil {
		return 0, err
	}
	return unread.UnreadCount, nil
}

func (s *PGStore) GetUnread(ctx context.Context, conversationID, userID pgtype.UUID) (db.GetConversationUnreadRow, error) {
	row, err := s.queries.GetConversationUnread(ctx, db.GetConversationUnreadParams{
		ID:     conversationID,
		UserID: userID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.GetConversationUnreadRow{}, ErrNotFound
		}
		return db.GetConversationUnreadRow{}, err
	}
	return row, nil
}
