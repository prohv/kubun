package e2ee

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kubun/kubun/backend/internal/platform/db"
)

const (
	MaxKeyPackagesPerBatch = 50
	MaxAvailablePackages   = 200
)

var (
	ErrNotFound            = errors.New("not found")
	ErrForbidden           = errors.New("forbidden")
	ErrInvalidDevice       = errors.New("invalid or revoked device")
	ErrEpochConflict       = errors.New("e2ee epoch conflict")
	ErrNotE2EEConversation = errors.New("conversation is not in e2ee mode")
	ErrTooManyKeyPackages  = errors.New("too many unconsumed key packages for device")
)

// ConversationState bundles current E2EE metadata and missed MLS commits.
type ConversationState struct {
	ConversationID pgtype.UUID
	Type           string
	EncryptionMode string
	CurrentEpoch   int64
	Commits        []db.E2eeCommit
}

// Store abstracts zero-knowledge E2EE device, key-package, and MLS commit persistence.
type Store interface {
	RegisterDevice(ctx context.Context, userID pgtype.UUID, label string, identityPubKey []byte, keyPackages [][]byte) (db.UserDevice, error)
	ListMyDevices(ctx context.Context, userID pgtype.UUID) ([]db.UserDevice, error)
	RevokeDevice(ctx context.Context, deviceID, userID pgtype.UUID) error
	UploadKeyPackages(ctx context.Context, userID, deviceID pgtype.UUID, keyPackages [][]byte) (int64, error)
	ClaimUserKeyPackages(ctx context.Context, requesterID, targetUserID pgtype.UUID) ([]db.ClaimKeyPackagesForUserRow, error)
	GetConversationState(ctx context.Context, convID, userID pgtype.UUID, sinceEpoch int64) (ConversationState, error)
	SubmitCommit(ctx context.Context, convID, userID, senderDeviceID pgtype.UUID, expectedEpoch int64, commitPayload, welcomePayload []byte) (db.E2eeCommit, []pgtype.UUID, error)
}

// PGStore implements Store backed by PostgreSQL.
type PGStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

// NewPGStore creates a PostgreSQL-backed E2EE Store.
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{pool: pool, queries: db.New(pool)}
}

func (s *PGStore) RegisterDevice(ctx context.Context, userID pgtype.UUID, label string, identityPubKey []byte, keyPackages [][]byte) (db.UserDevice, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return db.UserDevice{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := s.queries.WithTx(tx)
	dev, err := q.CreateUserDevice(ctx, db.CreateUserDeviceParams{
		UserID:         userID,
		DeviceLabel:    label,
		IdentityPubKey: identityPubKey,
	})
	if err != nil {
		return db.UserDevice{}, err
	}

	for _, kp := range keyPackages {
		if _, err := q.InsertKeyPackage(ctx, db.InsertKeyPackageParams{
			UserID:     userID,
			DeviceID:   dev.ID,
			KeyPackage: kp,
		}); err != nil {
			return db.UserDevice{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return db.UserDevice{}, err
	}
	return dev, nil
}

func (s *PGStore) ListMyDevices(ctx context.Context, userID pgtype.UUID) ([]db.UserDevice, error) {
	return s.queries.ListActiveUserDevices(ctx, userID)
}

func (s *PGStore) RevokeDevice(ctx context.Context, deviceID, userID pgtype.UUID) error {
	_, err := s.queries.RevokeUserDevice(ctx, db.RevokeUserDeviceParams{
		ID:     deviceID,
		UserID: userID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func (s *PGStore) UploadKeyPackages(ctx context.Context, userID, deviceID pgtype.UUID, keyPackages [][]byte) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := s.queries.WithTx(tx)
	if _, err := q.GetActiveUserDevice(ctx, db.GetActiveUserDeviceParams{
		ID:     deviceID,
		UserID: userID,
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, ErrInvalidDevice
		}
		return 0, err
	}

	existing, err := q.CountAvailableKeyPackages(ctx, db.CountAvailableKeyPackagesParams{
		UserID:   userID,
		DeviceID: deviceID,
	})
	if err != nil {
		return 0, err
	}
	if existing+int64(len(keyPackages)) > MaxAvailablePackages {
		return existing, ErrTooManyKeyPackages
	}

	for _, kp := range keyPackages {
		if _, err := q.InsertKeyPackage(ctx, db.InsertKeyPackageParams{
			UserID:     userID,
			DeviceID:   deviceID,
			KeyPackage: kp,
		}); err != nil {
			return 0, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return existing + int64(len(keyPackages)), nil
}

func (s *PGStore) ClaimUserKeyPackages(ctx context.Context, requesterID, targetUserID pgtype.UUID) ([]db.ClaimKeyPackagesForUserRow, error) {
	if requesterID != targetUserID {
		shares, err := s.queries.SharesConversationWithUser(ctx, db.SharesConversationWithUserParams{
			UserID:   requesterID,
			UserID_2: targetUserID,
		})
		if err != nil {
			return nil, err
		}
		if !shares {
			return nil, ErrForbidden
		}
	}

	return s.queries.ClaimKeyPackagesForUser(ctx, targetUserID)
}

func (s *PGStore) GetConversationState(ctx context.Context, convID, userID pgtype.UUID, sinceEpoch int64) (ConversationState, error) {
	meta, err := s.queries.GetConversationE2EEState(ctx, db.GetConversationE2EEStateParams{
		ID:     convID,
		UserID: userID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ConversationState{}, ErrNotFound
		}
		return ConversationState{}, err
	}

	commits, err := s.queries.ListE2EECommitsSince(ctx, db.ListE2EECommitsSinceParams{
		ConversationID: convID,
		Epoch:          sinceEpoch,
	})
	if err != nil {
		return ConversationState{}, err
	}

	return ConversationState{
		ConversationID: meta.ID,
		Type:           meta.Type,
		EncryptionMode: meta.EncryptionMode,
		CurrentEpoch:   meta.E2eeEpoch,
		Commits:        commits,
	}, nil
}

func (s *PGStore) SubmitCommit(ctx context.Context, convID, userID, senderDeviceID pgtype.UUID, expectedEpoch int64, commitPayload, welcomePayload []byte) (db.E2eeCommit, []pgtype.UUID, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return db.E2eeCommit{}, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := s.queries.WithTx(tx)

	meta, err := q.GetConversationE2EEState(ctx, db.GetConversationE2EEStateParams{
		ID:     convID,
		UserID: userID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.E2eeCommit{}, nil, ErrNotFound
		}
		return db.E2eeCommit{}, nil, err
	}
	if meta.EncryptionMode != "e2ee" {
		return db.E2eeCommit{}, nil, ErrNotE2EEConversation
	}

	if _, err := q.GetActiveUserDevice(ctx, db.GetActiveUserDeviceParams{
		ID:     senderDeviceID,
		UserID: userID,
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.E2eeCommit{}, nil, ErrInvalidDevice
		}
		return db.E2eeCommit{}, nil, err
	}

	if meta.E2eeEpoch != expectedEpoch {
		return db.E2eeCommit{}, nil, ErrEpochConflict
	}

	newEpoch, err := q.AdvanceConversationEpoch(ctx, db.AdvanceConversationEpochParams{
		ID:        convID,
		E2eeEpoch: expectedEpoch,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.E2eeCommit{}, nil, ErrEpochConflict
		}
		return db.E2eeCommit{}, nil, err
	}

	commit, err := q.InsertE2EECommit(ctx, db.InsertE2EECommitParams{
		ConversationID: convID,
		SenderDeviceID: senderDeviceID,
		Epoch:          newEpoch,
		CommitPayload:  commitPayload,
		WelcomePayload: welcomePayload,
	})
	if err != nil {
		return db.E2eeCommit{}, nil, err
	}

	memberIDs, err := q.ListActiveMemberIDs(ctx, convID)
	if err != nil {
		return db.E2eeCommit{}, nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return db.E2eeCommit{}, nil, err
	}
	return commit, memberIDs, nil
}
