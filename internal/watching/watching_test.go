package watching

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/yomiwatch/yomi-server/internal/db"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func open(t *testing.T) *sql.DB {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "yomi.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

// progress stores progress of an item updated at.
func progress(t *testing.T, d *sql.DB, at time.Time) {
	t.Helper()
	for _, q := range []string{
		`INSERT INTO libraries(kind, path) VALUES('movies', '/media')`,
		`INSERT INTO items(kind, library_id, title) VALUES('movie', 1, 'A')`,
		`INSERT INTO profiles(name) VALUES('P')`,
	} {
		if _, err := d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Exec(`INSERT INTO progress(profile_id, item_id, position_s, updated_at) VALUES(1, 1, 100, ?)`, at.Unix()); err != nil {
		t.Fatal(err)
	}
}

func TestSomeone(t *testing.T) {
	now := time.Date(2026, 12, 6, 20, 0, 0, 0, time.UTC)
	d := open(t)
	if Someone(context.Background(), d, now, quiet) {
		t.Error("watching without progress")
	}
	progress(t, d, now.Add(-10*time.Second))
	if !Someone(context.Background(), d, now, quiet) {
		t.Error("not watching with progress 10 s ago")
	}
	if Someone(context.Background(), d, now.Add(2*time.Minute), quiet) {
		t.Error("watching with progress 2 min ago")
	}
}

// Progress that cannot be read counts as watching: heavy work waits.
func TestSomeoneUnknownWaits(t *testing.T) {
	d := open(t)
	d.Close()
	if !Someone(context.Background(), d, time.Now(), quiet) {
		t.Error("not watching when progress cannot be read")
	}
}

func TestGuardStops(t *testing.T) {
	stop := make(chan struct{})
	cancelled := false
	stopped := Guard(context.Background(), time.Millisecond, func(context.Context) bool {
		select {
		case <-stop:
			return true
		default:
			return false
		}
	}, func(ctx context.Context) {
		close(stop)
		select {
		case <-ctx.Done():
			cancelled = true
		case <-time.After(5 * time.Second):
		}
	})
	if !stopped || !cancelled {
		t.Errorf("stopped %v cancelled %v", stopped, cancelled)
	}
}

func TestGuardRunsToTheEnd(t *testing.T) {
	ran := false
	stopped := Guard(context.Background(), time.Millisecond, func(context.Context) bool { return false },
		func(ctx context.Context) {
			time.Sleep(5 * time.Millisecond)
			ran = ctx.Err() == nil
		})
	if stopped || !ran {
		t.Errorf("stopped %v ran %v", stopped, ran)
	}
}

// The end of ctx itself is no stop by the guard.
func TestGuardCtxEnded(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stopped := Guard(ctx, time.Millisecond, func(context.Context) bool { return true }, func(c context.Context) {
		cancel()
		<-c.Done()
	})
	if stopped {
		t.Error("stopped by the guard after ctx ended")
	}
}
