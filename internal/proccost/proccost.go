// Package proccost measures what background child processes (ffmpeg,
// ffprobe) cost: their wall time and the CPU time they used. A worker
// starts a Meter on its context; the code that runs a process calls Done
// after it ends, which adds the cost to every Meter on the context (one
// per file inside one per run). Without a Meter, Done does nothing, so the
// functions that run processes need no other change.
package proccost

import (
	"context"
	"log/slog"
	"os/exec"
	"sync"
	"time"
)

// Heavy is the CPU time from which one unit of work (a file) is worth an
// Info line of its own (Cost.Level).
const Heavy = 10 * time.Minute

// Cost is what child processes took: Wall is how long they ran, CPU the
// user and system time they used. CPU/Wall is how many cores were busy.
type Cost struct {
	Wall, CPU time.Duration
}

// Add returns c and o together.
func (c Cost) Add(o Cost) Cost { return Cost{Wall: c.Wall + o.Wall, CPU: c.CPU + o.CPU} }

// Attrs are c as log attributes: ms (wall) and cpuMs, in milliseconds.
func (c Cost) Attrs() []any {
	return []any{"ms", c.Wall.Milliseconds(), "cpuMs", c.CPU.Milliseconds()}
}

// Level is the log level for one unit of work that cost c: Info from
// Heavy CPU time, else Debug.
func (c Cost) Level() slog.Level {
	if c.CPU >= Heavy {
		return slog.LevelInfo
	}
	return slog.LevelDebug
}

// Meter adds up the costs recorded on its context and those below it.
type Meter struct {
	parent *Meter
	mu     sync.Mutex
	c      Cost
}

type ctxKey struct{}

// Start returns a context with a new Meter, below the Meter of ctx if any:
// what is recorded on it counts in both.
func Start(ctx context.Context) (context.Context, *Meter) {
	parent, _ := ctx.Value(ctxKey{}).(*Meter)
	m := &Meter{parent: parent}
	return context.WithValue(ctx, ctxKey{}, m), m
}

// Total is what was recorded on m so far.
func (m *Meter) Total() Cost {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.c
}

// Record adds c to the Meter of ctx and those above it; without one it
// does nothing.
func Record(ctx context.Context, c Cost) {
	m, _ := ctx.Value(ctxKey{}).(*Meter)
	for ; m != nil; m = m.parent {
		m.mu.Lock()
		m.c = m.c.Add(c)
		m.mu.Unlock()
	}
}

// Done records the cost of cmd, which started at start, after it ended
// (Wait or Run returned); nothing when it never started.
func Done(ctx context.Context, cmd *exec.Cmd, start time.Time) {
	ps := cmd.ProcessState
	if ps == nil {
		return
	}
	Record(ctx, Cost{Wall: time.Since(start), CPU: ps.UserTime() + ps.SystemTime()})
}
