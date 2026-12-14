package worker

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/ai"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"go.uber.org/zap"
)

const (
	defaultConcurrency      = 4
	defaultJobLockSeconds   = 90
	defaultMaxAttempts      = 3
	defaultMaxBatchMessages = 500
	defaultMaxBatchChars    = 50_000
)

var retryBackoffs = []time.Duration{
	30 * time.Second,
	2 * time.Minute,
	10 * time.Minute,
}

// Broadcaster delivers real-time intelligence update events to connected clients.
type Broadcaster interface {
	BroadcastToUsers(userIDs []pgtype.UUID, event any)
}

// Config tunes Worker concurrency and batch limits.
type Config struct {
	Concurrency      int
	JobLockSeconds   int32
	MaxAttempts      int32
	MaxBatchMessages int32
	MaxBatchChars    int
}

// Worker drains AI processing jobs without idle DB polling.
type Worker struct {
	store       Store
	provider    ai.AIProvider
	broadcaster Broadcaster
	log         *zap.Logger
	cfg         Config

	wakeCh chan struct{}

	mu     sync.Mutex
	timers map[string]*time.Timer
	wg     sync.WaitGroup
}

// New constructs an event-driven Worker. provider may be nil when AI is disabled.
func New(store Store, provider ai.AIProvider, broadcaster Broadcaster, log *zap.Logger, cfg ...Config) *Worker {
	c := Config{
		Concurrency:      defaultConcurrency,
		JobLockSeconds:   defaultJobLockSeconds,
		MaxAttempts:      defaultMaxAttempts,
		MaxBatchMessages: defaultMaxBatchMessages,
		MaxBatchChars:    defaultMaxBatchChars,
	}
	if len(cfg) > 0 {
		if cfg[0].Concurrency > 0 {
			c.Concurrency = cfg[0].Concurrency
		}
		if cfg[0].JobLockSeconds > 0 {
			c.JobLockSeconds = cfg[0].JobLockSeconds
		}
		if cfg[0].MaxAttempts > 0 {
			c.MaxAttempts = cfg[0].MaxAttempts
		}
		if cfg[0].MaxBatchMessages > 0 {
			c.MaxBatchMessages = cfg[0].MaxBatchMessages
		}
		if cfg[0].MaxBatchChars > 0 {
			c.MaxBatchChars = cfg[0].MaxBatchChars
		}
	}
	if log == nil {
		log = zap.NewNop()
	}
	return &Worker{
		store:       store,
		provider:    provider,
		broadcaster: broadcaster,
		log:         log,
		cfg:         c,
		wakeCh:      make(chan struct{}, 1),
		timers:      make(map[string]*time.Timer),
	}
}

// Start launches bounded worker loops and runs one startup sweep (zero idle polling).
func (w *Worker) Start(ctx context.Context) {
	if w.provider == nil {
		w.log.Warn("ai worker disabled: GEMINI_API_KEY not configured")
		return
	}

	jobWakeCh := make(chan struct{}, w.cfg.Concurrency)

	// Coordinator wakes workers on startup, signals, or scheduled timers.
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		defer close(jobWakeCh)
		defer w.stopAllTimers()

		w.scheduleEarliestPendingTimer(ctx)
		w.notifyWorkers(jobWakeCh)

		for {
			select {
			case <-ctx.Done():
				return
			case <-w.wakeCh:
				w.notifyWorkers(jobWakeCh)
			}
		}
	}()

	for i := 0; i < w.cfg.Concurrency; i++ {
		w.wg.Add(1)
		go func() {
			defer w.wg.Done()
			w.runLoop(ctx, jobWakeCh)
		}()
	}
}

// Wait blocks until all worker goroutines and in-flight jobs finish.
func (w *Worker) Wait() {
	w.wg.Wait()
}

// Wake triggers an immediate drain pass.
func (w *Worker) Wake() {
	select {
	case w.wakeCh <- struct{}{}:
	default:
	}
}

// Schedule implements messages.JobScheduler: debounces or triggers immediate execution.
func (w *Worker) Schedule(conversationID pgtype.UUID, delay time.Duration) {
	key := conversationID.String()

	w.mu.Lock()
	if old, exists := w.timers[key]; exists {
		old.Stop()
		delete(w.timers, key)
	}
	if delay <= 0 {
		w.mu.Unlock()
		w.Wake()
		return
	}
	w.timers[key] = time.AfterFunc(delay, func() {
		w.mu.Lock()
		delete(w.timers, key)
		w.mu.Unlock()
		w.Wake()
	})
	w.mu.Unlock()
}

func (w *Worker) stopAllTimers() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for k, t := range w.timers {
		t.Stop()
		delete(w.timers, k)
	}
}

func (w *Worker) notifyWorkers(jobWakeCh chan<- struct{}) {
	for i := 0; i < w.cfg.Concurrency; i++ {
		select {
		case jobWakeCh <- struct{}{}:
		default:
			return
		}
	}
}

func (w *Worker) scheduleEarliestPendingTimer(ctx context.Context) {
	nextAt, err := w.store.GetNextPendingAvailableAt(ctx)
	if err != nil {
		return
	}
	delay := time.Until(nextAt)
	if delay < 0 {
		delay = 0
	}
	var dummy pgtype.UUID
	w.Schedule(dummy, delay)
}

func (w *Worker) runLoop(ctx context.Context, jobWakeCh <-chan struct{}) {
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-jobWakeCh:
			if !ok {
				return
			}
			w.drainReadyJobs(ctx)
		}
	}
}

func (w *Worker) drainReadyJobs(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		job, err := w.store.ClaimNextJob(ctx, w.cfg.JobLockSeconds)
		if err != nil {
			if !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
				w.log.Error("failed to claim processing job", zap.Error(err))
			}
			return
		}
		w.processJob(ctx, job)
	}
}

type jobPayload struct {
	UsageID string `json:"usage_id,omitempty"`
}

func parseUsageID(raw []byte) pgtype.UUID {
	var p jobPayload
	if len(raw) == 0 || json.Unmarshal(raw, &p) != nil || p.UsageID == "" {
		return pgtype.UUID{}
	}
	var id pgtype.UUID
	if id.Scan(p.UsageID) != nil {
		return pgtype.UUID{}
	}
	return id
}

func (w *Worker) processJob(ctx context.Context, job db.ProcessingJob) {
	usageID := parseUsageID(job.Payload)
	convID := job.ConversationID.String()

	jctx, err := w.store.LoadJobContext(ctx, job.ConversationID, w.cfg.MaxBatchMessages)
	if err != nil {
		w.handleFailure(ctx, job, usageID, "load_context_error")
		return
	}

	// Strict all-or-nothing consent and AI eligibility check right before inference.
	if !isEligible(jctx) {
		if err := w.store.CompleteSkipped(ctx, job, usageID); err != nil {
			w.log.Error("failed to complete skipped job", zap.String("conversation_id", convID), zap.Error(err))
		}
		return
	}

	batch, hasMore := buildMessageBatch(jctx.Messages, w.cfg.MaxBatchMessages, w.cfg.MaxBatchChars)
	if len(batch) == 0 {
		if err := w.store.CompleteSkipped(ctx, job, usageID); err != nil {
			w.log.Error("failed to complete empty job", zap.String("conversation_id", convID), zap.Error(err))
		}
		return
	}

	redacted := ai.RedactMessages(batch)
	startSeq := batch[0].SequenceNumber
	endSeq := batch[len(batch)-1].SequenceNumber

	payload, usage, err := w.provider.Summarize(ctx, ai.SummarizeRequest{
		ConversationID:   convID,
		ConversationType: jctx.ConversationType,
		PreviousSnapshot: jctx.PreviousSnapshot,
		Messages:         redacted,
	})
	if err != nil {
		code, retryable := ai.ClassifyError(err)
		if !retryable {
			// Force immediate dead-lettering on non-retryable failures (400 / safety).
			_, _ = w.store.FailJob(ctx, job, job.Attempts, 0, code, usageID)
			return
		}
		w.handleFailure(ctx, job, usageID, code)
		return
	}

	if err := w.store.SaveSuccess(ctx, SaveSuccessParams{
		Job:            job,
		Payload:        payload,
		SourceSeqStart: startSeq,
		SourceSeqEnd:   endSeq,
		TotalTokens:    usage.TotalTokens,
		HasMore:        hasMore,
		UsageID:        usageID,
	}); err != nil {
		w.handleFailure(ctx, job, usageID, "persist_snapshot_error")
		return
	}

	if w.broadcaster != nil && len(jctx.ActiveMemberIDs) > 0 {
		w.broadcaster.BroadcastToUsers(jctx.ActiveMemberIDs, map[string]any{
			"type": "conversation.intelligence_updated",
			"payload": map[string]any{
				"conversation_id":     convID,
				"source_sequence_end": endSeq,
			},
		})
	}

	if hasMore {
		w.Wake()
	}
}

func (w *Worker) handleFailure(ctx context.Context, job db.ProcessingJob, usageID pgtype.UUID, code string) {
	backoff := backoffDuration(job.Attempts)
	updated, err := w.store.FailJob(ctx, job, w.cfg.MaxAttempts, int32(backoff.Seconds()), code, usageID)
	if err != nil {
		w.log.Error("failed to mark processing job failed",
			zap.String("conversation_id", job.ConversationID.String()),
			zap.String("error_code", code),
			zap.Error(err),
		)
		return
	}

	if updated.Status == "pending" {
		w.Schedule(job.ConversationID, backoff)
	} else {
		w.log.Warn("processing job dead-lettered",
			zap.String("conversation_id", job.ConversationID.String()),
			zap.String("error_code", code),
			zap.Int32("attempts", updated.Attempts),
		)
	}
}

func isEligible(jctx *JobContext) bool {
	if jctx == nil || !jctx.AIEnabled || jctx.EncryptionMode == "e2ee" {
		return false
	}
	return jctx.ActiveMembers > 0 && jctx.GrantedMembers == jctx.ActiveMembers
}

func backoffDuration(attempts int32) time.Duration {
	idx := int(attempts) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(retryBackoffs) {
		idx = len(retryBackoffs) - 1
	}
	return retryBackoffs[idx]
}

func buildMessageBatch(rows []db.ListMessagesForAIProcessingRow, maxMsgs int32, maxChars int) ([]ai.RawMessage, bool) {
	if len(rows) == 0 {
		return nil, false
	}
	out := make([]ai.RawMessage, 0, len(rows))
	totalChars := 0
	truncated := false

	for _, row := range rows {
		if row.EncryptionMode != "" && row.EncryptionMode != "server_managed" {
			continue
		}
		body := messageTextForAI(row)
		if len(out) > 0 && totalChars+len(body) > maxChars {
			truncated = true
			break
		}
		totalChars += len(body)
		out = append(out, ai.RawMessage{
			SequenceNumber: row.SequenceNumber,
			SenderUsername: row.SenderUsername.String,
			Body:           body,
			CreatedAt:      row.CreatedAt.Time,
		})
	}

	hasMore := truncated || int32(len(rows)) >= maxMsgs
	return out, hasMore
}

func messageTextForAI(row db.ListMessagesForAIProcessingRow) string {
	switch row.MessageType {
	case "image":
		return "[image attachment]"
	case "audio":
		return "[audio attachment]"
	case "file":
		return "[file attachment]"
	default:
		return row.Body
	}
}
