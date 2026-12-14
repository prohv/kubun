package messages

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kubun/kubun/backend/internal/platform/db"
)

const (
	// OutboxDebounceDelay is the quiet-period debounce before background AI runs.
	OutboxDebounceDelay = 5 * time.Minute
	// OutboxCeilingMessages pins a conversation job to immediate flush after N unprocessed messages.
	OutboxCeilingMessages int64 = 25
	// DefaultOutboxIdempotencyKey coalesces background incremental runs per conversation.
	DefaultOutboxIdempotencyKey = "incremental"
)

// JobScheduler notifies the in-process worker of a debounced or immediate conversation job.
type JobScheduler interface {
	Schedule(conversationID pgtype.UUID, delay time.Duration)
}

var (
	ErrNotFound       = errors.New("not found")
	ErrForbidden      = errors.New("forbidden")
	ErrInvalidReplyTo = errors.New("invalid reply_to_message_id")
	ErrAlreadyDeleted = errors.New("message already deleted")
	ErrE2EERequired   = errors.New("conversation requires e2ee encrypted messages")
	ErrE2EEConflict   = errors.New("conversation is not in e2ee mode")
	ErrInvalidDevice  = errors.New("invalid or revoked sender device")
)

// SendParams captures message body and optional E2EE envelope fields.
type SendParams struct {
	Body           string
	ReplyTo        pgtype.UUID
	EncryptionMode string
	E2EEEpoch      pgtype.Int8
	SenderDeviceID pgtype.UUID
}

// Store abstracts message and read-state persistence for testing.
type Store interface {
	ListMessages(ctx context.Context, conversationID, userID pgtype.UUID, beforeSeq int64) ([]db.ListMessagesBeforeRow, error)
	SendMessage(ctx context.Context, conversationID, senderID pgtype.UUID, params SendParams) (db.Message, []pgtype.UUID, error)
	EditMessage(ctx context.Context, messageID, actorID pgtype.UUID, body string) (db.Message, []pgtype.UUID, error)
	DeleteMessage(ctx context.Context, messageID, actorID pgtype.UUID) (db.Message, []pgtype.UUID, error)
	MarkRead(ctx context.Context, conversationID, userID, messageID pgtype.UUID) (int64, error)
	GetUnread(ctx context.Context, conversationID, userID pgtype.UUID) (db.GetConversationUnreadRow, error)
}

// PGStore implements Store using pgxpool and sqlc.
type PGStore struct {
	pool      *pgxpool.Pool
	queries   *db.Queries
	scheduler JobScheduler
}

// NewPGStore constructs a PostgreSQL-backed message Store.
func NewPGStore(pool *pgxpool.Pool, schedulers ...JobScheduler) *PGStore {
	var sched JobScheduler
	if len(schedulers) > 0 {
		sched = schedulers[0]
	}
	return &PGStore{pool: pool, queries: db.New(pool), scheduler: sched}
}

// computeOutboxDelay returns 0 when unprocessed messages hit the ceiling, otherwise OutboxDebounceDelay.
func computeOutboxDelay(newSeq, lastProcessedSeq int64) time.Duration {
	if newSeq-lastProcessedSeq >= OutboxCeilingMessages {
		return 0
	}
	return OutboxDebounceDelay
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

func (s *PGStore) SendMessage(ctx context.Context, conversationID, senderID pgtype.UUID, params SendParams) (db.Message, []pgtype.UUID, error) {
	encMode := params.EncryptionMode
	if encMode == "" {
		encMode = "server_managed"
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return db.Message{}, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := s.queries.WithTx(tx)

	conv, err := q.GetConversationForMember(ctx, db.GetConversationForMemberParams{
		ID:     conversationID,
		UserID: senderID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.Message{}, nil, ErrNotFound
		}
		return db.Message{}, nil, err
	}

	if conv.EncryptionMode == "e2ee" && encMode != "e2ee" {
		return db.Message{}, nil, ErrE2EERequired
	}
	if conv.EncryptionMode != "e2ee" && encMode == "e2ee" {
		return db.Message{}, nil, ErrE2EEConflict
	}
	if encMode == "e2ee" {
		if !params.SenderDeviceID.Valid || !params.E2EEEpoch.Valid || params.E2EEEpoch.Int64 < 1 {
			return db.Message{}, nil, ErrInvalidDevice
		}
		if _, err := q.GetActiveUserDevice(ctx, db.GetActiveUserDeviceParams{
			ID:     params.SenderDeviceID,
			UserID: senderID,
		}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return db.Message{}, nil, ErrInvalidDevice
			}
			return db.Message{}, nil, err
		}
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
		Body:             params.Body,
		ReplyToMessageID: params.ReplyTo,
		EncryptionMode:   encMode,
		E2eeEpoch:        params.E2EEEpoch,
		SenderDeviceID:   params.SenderDeviceID,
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

	var (
		shouldSchedule bool
		scheduleDelay  time.Duration
	)
	if conv.AiEnabled && conv.EncryptionMode != "e2ee" && encMode == "server_managed" {
		var lastProcessedSeq int64
		state, err := q.GetAIProcessingState(ctx, conversationID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return db.Message{}, nil, err
		}
		if err == nil {
			lastProcessedSeq = state.LastProcessedSequence
		}

		scheduleDelay = computeOutboxDelay(msg.SequenceNumber, lastProcessedSeq)
		availableAt := time.Now().UTC().Add(scheduleDelay)
		if _, err := q.UpsertPendingProcessingJob(ctx, db.UpsertPendingProcessingJobParams{
			JobType:        "incremental_intelligence",
			ConversationID: conversationID,
			IdempotencyKey: DefaultOutboxIdempotencyKey,
			Payload:        []byte("{}"),
			AvailableAt:    pgtype.Timestamptz{Time: availableAt, Valid: true},
		}); err != nil {
			return db.Message{}, nil, err
		}
		shouldSchedule = true
	}

	memberIDs, err := q.ListActiveMemberIDs(ctx, conversationID)
	if err != nil {
		return db.Message{}, nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return db.Message{}, nil, err
	}
	if shouldSchedule && s.scheduler != nil {
		s.scheduler.Schedule(conversationID, scheduleDelay)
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
