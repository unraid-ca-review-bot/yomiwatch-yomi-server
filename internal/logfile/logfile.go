// Package logfile keeps the server's log in a file per day,
// yomi-YYYY-MM-DD.log in local time, and removes the files older than a
// number of days, so the log can be read back after the container's own
// output is gone (a new container, a restart).
package logfile

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	prefix = "yomi-"
	suffix = ".log"
	layout = "2006-01-02"
)

// Writer writes to the file of the current day. Each Write is appended
// whole (slog writes one record per call), so lines from several
// goroutines do not mix. It never fails the caller: a line that cannot be
// written is dropped (the log also goes to the container's output), and
// the file is opened again on the next write.
type Writer struct {
	dir  string
	keep int
	loc  *time.Location
	now  func() time.Time

	mu  sync.Mutex
	day string
	f   *os.File
}

// New writes to dir (created when needed), keeping today's file and those
// of the keepDays days before it. now nil: time.Now.
func New(dir string, keepDays int, loc *time.Location, now func() time.Time) *Writer {
	if now == nil {
		now = time.Now
	}
	if loc == nil {
		loc = time.Local
	}
	return &Writer{dir: dir, keep: keepDays, loc: loc, now: now}
}

func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	day := w.now().In(w.loc).Format(layout)
	if w.f == nil || day != w.day {
		w.open(day)
	}
	if w.f != nil {
		if _, err := w.f.Write(p); err != nil {
			w.close() // opened again on the next write
		}
	}
	return len(p), nil
}

// Close closes the current file.
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.close()
}

func (w *Writer) close() error {
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}

func (w *Writer) open(day string) {
	w.close()
	if err := os.MkdirAll(w.dir, 0o755); err != nil {
		return
	}
	path := filepath.Join(w.dir, prefix+day+suffix)
	// Only a regular file: never write through a link someone put there.
	if fi, err := os.Lstat(path); err == nil && !fi.Mode().IsRegular() {
		return
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return
	}
	newDay := day != w.day
	w.f, w.day = f, day
	if newDay {
		w.prune(day)
	}
}

// prune removes the log files from before the keep days before today.
func (w *Writer) prune(today string) {
	t, err := time.Parse(layout, today)
	if err != nil {
		return
	}
	oldest := t.AddDate(0, 0, -w.keep).Format(layout)
	entries, err := os.ReadDir(w.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		n := e.Name()
		d, ok := strings.CutPrefix(n, prefix)
		if !ok {
			continue
		}
		d, ok = strings.CutSuffix(d, suffix)
		if !ok || !e.Type().IsRegular() {
			continue
		}
		if _, err := time.Parse(layout, d); err != nil {
			continue // not one of ours
		}
		if d < oldest {
			_ = os.Remove(filepath.Join(w.dir, n))
		}
	}
}
