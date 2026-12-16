// Package watching tells background work whether someone is watching, so
// heavy work (ffmpeg over a whole file) waits and leaves the CPU and the
// disk to playback.
package watching

import (
	"context"
	"database/sql"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// For: progress stored this recently means someone is watching (the
	// players store it every few seconds).
	For = 60 * time.Second
	// Every is how often running work checks whether someone started
	// watching (Guard).
	Every = 10 * time.Second
)

// Someone reports whether someone is watching at now: progress stored in
// the last For. When that cannot be read it reports true (the work waits)
// and logs the error, unless ctx ended.
func Someone(ctx context.Context, db *sql.DB, now time.Time, log *slog.Logger) bool {
	var yes bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM progress WHERE updated_at >= ?)`,
		now.Add(-For).Unix()).Scan(&yes)
	if err != nil {
		if ctx.Err() == nil {
			log.Warn("reading progress failed", "err", err)
		}
		return true
	}
	return yes
}

// Guard runs fn with a context that is cancelled as soon as stop reports
// true, asked every interval while fn runs (stop gets ctx). stopped
// reports whether the guard cancelled it; not when ctx itself ended.
func Guard(ctx context.Context, every time.Duration, stop func(context.Context) bool, fn func(context.Context)) (stopped bool) {
	gctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var hit atomic.Bool
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if ctx.Err() == nil && stop(ctx) {
					hit.Store(true)
					cancel()
					return
				}
			}
		}
	})
	fn(gctx)
	close(done)
	wg.Wait()
	return hit.Load() && ctx.Err() == nil
}
