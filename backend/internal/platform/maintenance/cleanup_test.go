package maintenance

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type fakeStore struct {
	sessCalls atomic.Int32
	invCalls  atomic.Int32
	err       error
}

func (f *fakeStore) DeleteExpiredSessionsBatch(context.Context, int32) (int64, error) {
	f.sessCalls.Add(1)
	return 3, f.err
}

func (f *fakeStore) DeleteExpiredInvitationsBatch(context.Context, int32) (int64, error) {
	f.invCalls.Add(1)
	return 2, f.err
}

func TestCleanerRunAndShutdown(t *testing.T) {
	fs := &fakeStore{}
	c := NewCleaner(fs, zap.NewNop(), 10*time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	c.Start(ctx)

	require.Eventually(t, func() bool {
		return fs.sessCalls.Load() >= 1 && fs.invCalls.Load() >= 1
	}, time.Second, 5*time.Millisecond)

	cancel()
	c.Wait()

	// Also verifies error path does not panic.
	fsErr := &fakeStore{err: errors.New("db busy")}
	NewCleaner(fsErr, zap.NewNop()).RunOnce(context.Background())
	require.Equal(t, int32(1), fsErr.sessCalls.Load())
}
