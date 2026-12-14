package maintenance

import (
	"context"
	"sync"
	"time"

	"github.com/kubun/kubun/backend/internal/platform/db"
	"go.uber.org/zap"
)

const (
	defaultInterval  = 1 * time.Hour
	defaultBatchSize = 500
)

// Store abstracts bounded maintenance cleanup queries for testing.
type Store interface {
	DeleteExpiredSessionsBatch(ctx context.Context, limit int32) (int64, error)
	DeleteExpiredInvitationsBatch(ctx context.Context, limit int32) (int64, error)
}

// PGStore wraps sqlc Queries for maintenance cleanup.
type PGStore struct {
	queries *db.Queries
}

// NewPGStore creates a PostgreSQL-backed maintenance Store.
func NewPGStore(queries *db.Queries) *PGStore {
	return &PGStore{queries: queries}
}

func (s *PGStore) DeleteExpiredSessionsBatch(ctx context.Context, limit int32) (int64, error) {
	return s.queries.DeleteExpiredSessionsBatch(ctx, limit)
}

func (s *PGStore) DeleteExpiredInvitationsBatch(ctx context.Context, limit int32) (int64, error) {
	return s.queries.DeleteExpiredInvitationsBatch(ctx, limit)
}

// Cleaner periodically purges expired sessions and invitations in small batches.
type Cleaner struct {
	store     Store
	log       *zap.Logger
	interval  time.Duration
	batchSize int32
	wg        sync.WaitGroup
}

// NewCleaner constructs a Cleaner with bounded batch size.
func NewCleaner(store Store, log *zap.Logger, interval ...time.Duration) *Cleaner {
	iv := defaultInterval
	if len(interval) > 0 && interval[0] > 0 {
		iv = interval[0]
	}
	if log == nil {
		log = zap.NewNop()
	}
	return &Cleaner{
		store:     store,
		log:       log,
		interval:  iv,
		batchSize: defaultBatchSize,
	}
}

// Start launches the background cleanup loop until ctx is canceled.
func (c *Cleaner) Start(ctx context.Context) {
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		ticker := time.NewTicker(c.interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				c.RunOnce(ctx)
			}
		}
	}()
}

// Wait blocks until the cleanup goroutine exits.
func (c *Cleaner) Wait() {
	c.wg.Wait()
}

// RunOnce executes one bounded cleanup pass for expired sessions and invitations.
func (c *Cleaner) RunOnce(ctx context.Context) {
	if sessDeleted, err := c.store.DeleteExpiredSessionsBatch(ctx, c.batchSize); err != nil {
		if ctx.Err() == nil {
			c.log.Warn("session cleanup failed", zap.Error(err))
		}
	} else if sessDeleted > 0 {
		c.log.Info("cleaned expired sessions", zap.Int64("count", sessDeleted))
	}

	if invDeleted, err := c.store.DeleteExpiredInvitationsBatch(ctx, c.batchSize); err != nil {
		if ctx.Err() == nil {
			c.log.Warn("invitation cleanup failed", zap.Error(err))
		}
	} else if invDeleted > 0 {
		c.log.Info("cleaned expired invitations", zap.Int64("count", invDeleted))
	}
}
