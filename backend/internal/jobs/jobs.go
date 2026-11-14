// Package jobs is a small background job queue on PostgreSQL. Jobs are
// claimed with FOR UPDATE SKIP LOCKED, so any number of workers can run
// without a separate queue service.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/subhammahanty235/orcha-companion/backend/internal/ai"
	"github.com/subhammahanty235/orcha-companion/backend/internal/database"
)

// Job kinds.
const (
	KindExtractMemories = "extract_memories"
	KindSummarize       = "summarize_conversation"
	KindLateReply       = "late_reply"
	// KindOutfitChange: she is back from changing into an outfit the user asked for.
	KindOutfitChange = "outfit_change"
)

// Handler runs one job.
type Handler func(ctx context.Context, payload json.RawMessage) error

// Enqueue adds a job. With a dedupe key, a job of the same kind and key that
// is still queued absorbs this one, so a burst of messages produces a single
// extraction run.
func Enqueue(ctx context.Context, db database.DB, kind string, payload json.RawMessage, dedupeKey string, delay time.Duration) error {
	return EnqueueAttempts(ctx, db, kind, payload, dedupeKey, delay, 5)
}

// EnqueueAttempts is Enqueue with a custom number of attempts. Retries back
// off 30 s, 1, 2, 4, 8, 16, 32, 64 minutes.
func EnqueueAttempts(ctx context.Context, db database.DB, kind string, payload json.RawMessage, dedupeKey string, delay time.Duration, maxAttempts int) error {
	_, err := db.Exec(ctx, `INSERT INTO jobs (kind, payload, dedupe_key, run_at, max_attempts) VALUES ($1, $2, $3, now() + $4::interval, $5)
		ON CONFLICT (kind, dedupe_key) WHERE status = 'queued' AND dedupe_key <> '' DO NOTHING`,
		kind, payload, dedupeKey, fmt.Sprintf("%d milliseconds", delay.Milliseconds()), maxAttempts)
	return err
}

// Worker polls for jobs.
type Worker struct {
	DB       *pgxpool.Pool
	Log      *slog.Logger
	Handlers map[string]Handler
	Poll     time.Duration
	// Timeout bounds one job run.
	Timeout time.Duration
}

type job struct {
	ID          int64
	Kind        string
	Payload     json.RawMessage
	Attempts    int
	MaxAttempts int
}

// Run processes jobs until ctx is cancelled.
func (w *Worker) Run(ctx context.Context) {
	poll := w.Poll
	if poll == 0 {
		poll = 2 * time.Second
	}
	t := time.NewTicker(poll)
	defer t.Stop()
	lastRecover := time.Time{}
	for {
		if time.Since(lastRecover) > time.Minute {
			w.recoverStale(ctx)
			lastRecover = time.Now()
		}
		for {
			ran, err := w.RunOne(ctx)
			if err != nil && ctx.Err() == nil {
				w.Log.Error("job worker", "err", err)
			}
			if !ran || ctx.Err() != nil {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// RunOne claims and runs one due job. It reports whether a job ran.
func (w *Worker) RunOne(ctx context.Context) (bool, error) {
	var j job
	err := w.DB.QueryRow(ctx, `UPDATE jobs SET status = 'running', locked_at = now(), attempts = attempts + 1, updated_at = now()
		WHERE id = (SELECT id FROM jobs WHERE status = 'queued' AND run_at <= now()
		            ORDER BY run_at FOR UPDATE SKIP LOCKED LIMIT 1)
		RETURNING id, kind, payload, attempts, max_attempts`).Scan(&j.ID, &j.Kind, &j.Payload, &j.Attempts, &j.MaxAttempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	h, ok := w.Handlers[j.Kind]
	if !ok {
		_, err := w.DB.Exec(ctx, `UPDATE jobs SET status = 'failed', last_error = 'no handler', updated_at = now() WHERE id = $1`, j.ID)
		return true, err
	}
	timeout := w.Timeout
	if timeout == 0 {
		timeout = 3 * time.Minute
	}
	jctx, cancel := context.WithTimeout(ctx, timeout)
	runErr := safeRun(jctx, h, j.Payload)
	cancel()
	if runErr == nil {
		_, err := w.DB.Exec(ctx, `UPDATE jobs SET status = 'done', updated_at = now() WHERE id = $1`, j.ID)
		return true, err
	}
	w.Log.Warn("job failed", "kind", j.Kind, "id", j.ID, "attempt", j.Attempts, "err", runErr)
	var pe *ai.Error
	permanent := errors.As(runErr, &pe) && !pe.Retryable()
	if j.Attempts >= j.MaxAttempts || permanent {
		_, err = w.DB.Exec(ctx, `UPDATE jobs SET status = 'failed', last_error = $2, updated_at = now() WHERE id = $1`, j.ID, truncate(runErr.Error()))
	} else {
		backoff := time.Duration(1<<min(j.Attempts, 8)) * 15 * time.Second
		_, err = w.DB.Exec(ctx, `UPDATE jobs SET status = 'queued', last_error = $2, run_at = now() + $3::interval, updated_at = now() WHERE id = $1`,
			j.ID, truncate(runErr.Error()), fmt.Sprintf("%d seconds", int(backoff.Seconds())))
	}
	if database.IsUniqueViolation(err, "jobs_dedupe_idx") {
		// A newer job with the same key is already queued and will cover it.
		_, err = w.DB.Exec(ctx, `UPDATE jobs SET status = 'done', last_error = 'superseded', updated_at = now() WHERE id = $1`, j.ID)
	}
	return true, err
}

func safeRun(ctx context.Context, h Handler, payload json.RawMessage) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("panic: %v", v)
		}
	}()
	return h(ctx, payload)
}

// recoverStale requeues jobs whose worker died mid-run, and prunes old
// finished jobs.
func (w *Worker) recoverStale(ctx context.Context) {
	if _, err := w.DB.Exec(ctx, `UPDATE jobs SET status = 'queued', updated_at = now()
		WHERE status = 'running' AND locked_at < now() - interval '10 minutes'
		  AND NOT EXISTS (SELECT 1 FROM jobs q WHERE q.status = 'queued' AND q.kind = jobs.kind AND q.dedupe_key = jobs.dedupe_key AND jobs.dedupe_key <> '')`); err != nil {
		w.Log.Warn("recover stale jobs", "err", err)
	}
	if _, err := w.DB.Exec(ctx, `DELETE FROM jobs WHERE status IN ('done', 'failed') AND updated_at < now() - interval '7 days'`); err != nil {
		w.Log.Warn("prune jobs", "err", err)
	}
}

func truncate(s string) string {
	if len(s) > 500 {
		return s[:500]
	}
	return s
}
