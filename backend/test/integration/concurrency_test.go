package integration_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kubun/kubun/backend/internal/consent"
	"github.com/kubun/kubun/backend/internal/conversations"
	"github.com/kubun/kubun/backend/internal/e2ee"
	"github.com/kubun/kubun/backend/internal/intelligence"
	"github.com/kubun/kubun/backend/internal/messages"
	"github.com/kubun/kubun/backend/internal/platform/database"
	"github.com/kubun/kubun/backend/internal/worker"
	"github.com/stretchr/testify/require"
)

func setupConcurrencyDB(t *testing.T) *pgxpool.Pool {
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
	return pool
}

func insertUser(t *testing.T, pool *pgxpool.Pool, username string) pgtype.UUID {
	t.Helper()
	var id pgtype.UUID
	err := pool.QueryRow(context.Background(), `
		INSERT INTO users (username, display_name, email)
		VALUES ($1, $2, $3)
		RETURNING id
	`, username, username, username+"@kubun.test").Scan(&id)
	require.NoError(t, err)
	return id
}

func TestPostgresConcurrency(t *testing.T) {
	pool := setupConcurrencyDB(t)
	ctx := context.Background()

	alice := insertUser(t, pool, "alice")
	bob := insertUser(t, pool, "bob")

	convStore := conversations.NewPGStore(pool)
	group, err := convStore.CreateGroupConversation(ctx, alice, "Concurrent Group", "", []pgtype.UUID{bob})
	require.NoError(t, err)

	// 1. 20 concurrent SendMessage calls -> gap-free monotonic sequences + 1 coalesced outbox job.
	msgStore := messages.NewPGStore(pool)
	const nMsgs = 20
	var wg sync.WaitGroup
	seqs := make([]int64, nMsgs)
	errs := make([]error, nMsgs)
	for i := 0; i < nMsgs; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			msg, _, sendErr := msgStore.SendMessage(ctx, group.ID, alice, messages.SendParams{
				Body:           "concurrent message",
				EncryptionMode: "server_managed",
			})
			errs[idx] = sendErr
			seqs[idx] = msg.SequenceNumber
		}(i)
	}
	wg.Wait()

	seen := make(map[int64]bool, nMsgs)
	for i := 0; i < nMsgs; i++ {
		require.NoError(t, errs[i])
		seen[seqs[i]] = true
	}
	require.Len(t, seen, nMsgs)
	for s := int64(1); s <= nMsgs; s++ {
		require.True(t, seen[s], "missing sequence %d", s)
	}

	var pendingJobs int
	err = pool.QueryRow(ctx, `SELECT COUNT(*) FROM processing_jobs WHERE conversation_id = $1 AND status = 'pending'`, group.ID).Scan(&pendingJobs)
	require.NoError(t, err)
	require.Equal(t, 1, pendingJobs)

	// Make the coalesced outbox job immediately claimable for the SKIP LOCKED test.
	_, err = pool.Exec(ctx, `UPDATE processing_jobs SET available_at = now() - interval '1 second' WHERE conversation_id = $1 AND status = 'pending'`, group.ID)
	require.NoError(t, err)

	// 2. Concurrent SKIP LOCKED job claim -> only 1 worker claims the single pending job.
	wStore := worker.NewPGStore(pool)
	var claimed atomic.Int32
	var noRows atomic.Int32
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, cErr := wStore.ClaimNextJob(ctx, 60)
			if cErr == nil {
				claimed.Add(1)
			} else if errors.Is(cErr, pgx.ErrNoRows) {
				noRows.Add(1)
			} else {
				t.Errorf("unexpected claim error: %v", cErr)
			}
		}()
	}
	wg.Wait()
	require.Equal(t, int32(1), claimed.Load())
	require.Equal(t, int32(1), noRows.Load())

	// 3. 15 concurrent manual refreshes -> advisory lock strictly caps at 10.
	consentStore := consent.NewPGStore(pool)
	_, _, err = consentStore.RecordConsent(ctx, group.ID, bob, "granted", 1)
	require.NoError(t, err)

	intelStore := intelligence.NewPGStore(pool)
	var queued atomic.Int32
	var quotaHit atomic.Int32
	for i := 0; i < 15; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, rErr := intelStore.RequestManualRefresh(ctx, group.ID, alice)
			if rErr == nil && res.Queued {
				queued.Add(1)
			} else if errors.Is(rErr, intelligence.ErrQuotaExceeded) {
				quotaHit.Add(1)
			} else if rErr != nil {
				t.Errorf("unexpected refresh error: %v", rErr)
			}
		}()
	}
	wg.Wait()
	require.Equal(t, int32(10), queued.Load())
	require.Equal(t, int32(5), quotaHit.Load())

	// 4. 10 concurrent E2EE MLS commits at epoch 0 -> exactly 1 wins, 9 get ErrEpochConflict.
	dm, err := convStore.CreateDirectConversation(ctx, alice, bob)
	require.NoError(t, err)
	e2eeStore := e2ee.NewPGStore(pool)
	dev, err := e2eeStore.RegisterDevice(ctx, alice, "Alice Laptop", make([]byte, 32), [][]byte{make([]byte, 64)})
	require.NoError(t, err)

	var commitWins atomic.Int32
	var commitConflicts atomic.Int32
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, cErr := e2eeStore.SubmitCommit(ctx, dm.ID, alice, dev.ID, 0, []byte("commit"), []byte("welcome"))
			if cErr == nil {
				commitWins.Add(1)
			} else if errors.Is(cErr, e2ee.ErrEpochConflict) {
				commitConflicts.Add(1)
			} else {
				t.Errorf("unexpected commit error: %v", cErr)
			}
		}()
	}
	wg.Wait()
	require.Equal(t, int32(1), commitWins.Load())
	require.Equal(t, int32(9), commitConflicts.Load())
}
