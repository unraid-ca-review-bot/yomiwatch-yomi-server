// Package watch watches the folders of the libraries and asks for a scan of
// a library once its folders have been quiet for a while.
package watch

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Library is a library to watch.
type Library struct {
	ID   int64
	Path string
}

// Options tune the timing; zero values take the defaults.
type Options struct {
	Quiet   time.Duration // 0: 30 s
	MaxWait time.Duration // 0: 5 min
	// Reload: how often the watches are reloaded without a change; 0: once
	// a day. A reload walks every folder of every library (which can wake
	// the disks of an Unraid array); new folders are watched through their
	// create events, a changed library list reloads at once (Reload) and an
	// overflow too, so this is only a safety net.
	Reload time.Duration
	// Reports tells whether changes below a library's path reach the
	// watcher; nil: by its file system type (pathReportsChanges).
	Reports func(path string) bool
}

type pending struct{ first, last time.Time }

// Watcher watches library folders. All state belongs to Run's goroutine.
type Watcher struct {
	libraries func(ctx context.Context) ([]Library, error)
	scan      func(ctx context.Context, id int64) (busy bool)
	log       *slog.Logger
	o         Options
	reload    chan struct{}
	errs      chan error // more watch errors (a test seam), handled as fsnotify's

	fsw     *fsnotify.Watcher
	libs    []Library
	dirs    map[int64]map[string]bool // watched folders per library
	changed map[int64]*pending
	loaded  bool

	// covered: the libraries whose folders are all watched on a file system
	// that reports changes (set by load, read by Covered).
	covMu   sync.Mutex
	covered map[int64]bool
}

// New returns a watcher. scan returns true when the library was busy (already
// being scanned): it is then due again after Quiet.
func New(libraries func(ctx context.Context) ([]Library, error), scan func(ctx context.Context, id int64) (busy bool), log *slog.Logger, o Options) *Watcher {
	if o.Quiet == 0 {
		o.Quiet = 30 * time.Second
	}
	if o.MaxWait == 0 {
		o.MaxWait = 5 * time.Minute
	}
	if o.Reload == 0 {
		o.Reload = 24 * time.Hour
	}
	if o.Reports == nil {
		o.Reports = pathReportsChanges
	}
	return &Watcher{
		libraries: libraries,
		scan:      scan,
		log:       log,
		o:         o,
		reload:    make(chan struct{}, 1),
		errs:      make(chan error, 1),
		dirs:      map[int64]map[string]bool{},
		changed:   map[int64]*pending{},
	}
}

// Covered reports whether library id is fully watched on a file system that
// reports changes: a new or changed file then shows up through the watcher,
// so a periodic full scan is only a safety net. False until Run has loaded
// the libraries, and when the watcher cannot run.
func (w *Watcher) Covered(id int64) bool {
	w.covMu.Lock()
	defer w.covMu.Unlock()
	return w.covered[id]
}

// Reload makes Run reload the libraries and their watches. It does not block
// and coalesces.
func (w *Watcher) Reload() {
	select {
	case w.reload <- struct{}{}:
	default:
	}
}

// Run watches until ctx is done.
func (w *Watcher) Run(ctx context.Context) {
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		w.log.Warn("library watcher could not start; libraries are scanned every 15 minutes", "err", err)
		<-ctx.Done()
		return
	}
	defer fsw.Close()
	w.fsw = fsw

	tick := time.NewTicker(w.o.Reload)
	defer tick.Stop()
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()

	w.load(ctx)
	for ctx.Err() == nil {
		w.arm(timer)
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-fsw.Events:
			if !ok {
				return
			}
			w.event(ev)
		case err, ok := <-fsw.Errors:
			if !ok {
				return
			}
			w.watchError(ctx, err)
		case err := <-w.errs:
			w.watchError(ctx, err)
		case <-w.reload:
			w.load(ctx)
		case <-tick.C:
			w.load(ctx)
		case <-timer.C:
			w.scanDue(ctx)
		}
	}
}

// watchError handles an error of the watcher. After an overflow events were
// lost, also those of new folders: watch them and scan every library.
func (w *Watcher) watchError(ctx context.Context, err error) {
	if !errors.Is(err, fsnotify.ErrEventOverflow) {
		w.log.Debug("watch error", "err", err)
		return
	}
	w.load(ctx)
	now := time.Now()
	for _, l := range w.libs {
		w.mark(l.ID, now)
	}
}

// arm sets the timer to the earliest due time.
func (w *Watcher) arm(t *time.Timer) {
	var next time.Time
	for _, p := range w.changed {
		if d := w.due(p); next.IsZero() || d.Before(next) {
			next = d
		}
	}
	if next.IsZero() {
		t.Stop()
		return
	}
	t.Reset(max(time.Until(next), 0))
}

func (w *Watcher) due(p *pending) time.Time {
	return minTime(p.last.Add(w.o.Quiet), p.first.Add(w.o.MaxWait))
}

func minTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func (w *Watcher) mark(id int64, now time.Time) {
	if p := w.changed[id]; p != nil {
		p.last = now
		return
	}
	w.changed[id] = &pending{first: now, last: now}
}

// scanDue scans the due libraries one at a time.
func (w *Watcher) scanDue(ctx context.Context) {
	for _, l := range w.libs {
		p := w.changed[l.ID]
		if p == nil || time.Now().Before(w.due(p)) {
			continue
		}
		if ctx.Err() != nil {
			return
		}
		delete(w.changed, l.ID)
		if w.scan(ctx, l.ID) {
			w.mark(l.ID, time.Now())
		}
	}
}

// owner returns the library whose path is the longest prefix of name.
func (w *Watcher) owner(name string) (Library, bool) {
	var best Library
	found := false
	for _, l := range w.libs {
		if name == l.Path || strings.HasPrefix(name, l.Path+string(filepath.Separator)) {
			if !found || len(l.Path) > len(best.Path) {
				best, found = l, true
			}
		}
	}
	return best, found
}

func (w *Watcher) event(ev fsnotify.Event) {
	l, ok := w.owner(ev.Name)
	if !ok {
		return
	}
	w.mark(l.ID, time.Now())
	if ev.Has(fsnotify.Remove) || ev.Has(fsnotify.Rename) {
		w.unwatchTree(l.ID, ev.Name)
	}
	if ev.Has(fsnotify.Create) {
		if fi, err := os.Lstat(ev.Name); err == nil && fi.IsDir() {
			if err := w.watchTree(l.ID, ev.Name); err != nil {
				w.log.Debug("watching a new folder failed", "library", l.ID, "path", ev.Name, "err", err)
			}
		}
	}
}

// unwatchTree drops the watch of root and of every watched folder below it.
func (w *Watcher) unwatchTree(id int64, root string) {
	for d := range w.dirs[id] {
		if d == root || strings.HasPrefix(d, root+string(filepath.Separator)) {
			_ = w.fsw.Remove(d)
			delete(w.dirs[id], d)
		}
	}
}

// watchTree watches root and every folder below it (no symlinks followed,
// except that root itself may be a symlink to a folder). Watches are named
// by the paths under root, as the scanner names its files.
func (w *Watcher) watchTree(id int64, root string) error {
	var first error
	// The trailing separator makes the walk resolve a symlinked root.
	walkRoot := root + string(filepath.Separator)
	err := filepath.WalkDir(walkRoot, func(path string, d fs.DirEntry, err error) error {
		if path == walkRoot {
			path = root
		}
		if err != nil {
			if path == root {
				return err
			}
			if first == nil {
				first = err
			}
			return fs.SkipDir
		}
		if !d.IsDir() {
			return nil
		}
		if w.dirs[id][path] {
			return nil
		}
		if err := w.fsw.Add(path); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return fs.SkipDir // gone again
			}
			first = err
			return err
		}
		if w.dirs[id] == nil {
			w.dirs[id] = map[string]bool{}
		}
		w.dirs[id][path] = true
		return nil
	})
	if err != nil {
		return err
	}
	return first
}

// load reads the library list and brings the watches in line with it.
func (w *Watcher) load(ctx context.Context) {
	libs, err := w.libraries(ctx)
	if err != nil {
		if ctx.Err() == nil {
			w.log.Warn("loading the libraries to watch failed", "err", err)
		}
		return
	}
	// fsnotify drops a watch itself when its folder is unmounted or removed.
	listed := map[string]bool{}
	for _, p := range w.fsw.WatchList() {
		listed[p] = true
	}
	for _, dirs := range w.dirs {
		for d := range dirs {
			if !listed[d] {
				delete(dirs, d)
			}
		}
	}
	keep := map[int64]string{}
	for _, l := range libs {
		keep[l.ID] = filepath.Clean(l.Path)
	}
	for id, dirs := range w.dirs {
		if p, ok := keep[id]; ok && p == w.pathOf(id) {
			continue
		}
		for d := range dirs {
			_ = w.fsw.Remove(d)
		}
		delete(w.dirs, id)
		delete(w.changed, id)
	}
	w.libs = w.libs[:0]
	for _, l := range libs {
		w.libs = append(w.libs, Library{ID: l.ID, Path: keep[l.ID]})
	}
	for id := range w.changed {
		if _, ok := keep[id]; !ok {
			delete(w.changed, id)
		}
	}
	folders := 0
	covered := map[int64]bool{}
	for _, l := range w.libs {
		err := w.watchTree(l.ID, l.Path)
		covered[l.ID] = err == nil && w.o.Reports(l.Path)
		if err != nil {
			attrs := []any{"library", l.ID, "err", err}
			if errors.Is(err, syscall.ENOSPC) {
				attrs = append(attrs, "hint", "raise fs.inotify.max_user_watches on the host")
			}
			w.log.Warn("watching a library failed; it is scanned every 15 minutes", attrs...)
		}
		folders += len(w.dirs[l.ID])
	}
	w.covMu.Lock()
	w.covered = covered
	w.covMu.Unlock()
	if !w.loaded {
		w.loaded = true
		n := 0
		for _, c := range covered {
			if c {
				n++
			}
		}
		w.log.Info("library watcher started", "libraries", len(w.libs), "folders", folders,
			"covered", n) // covered: fully scanned once a day instead of every 15 minutes
	} else {
		w.log.Debug("library watcher reloaded", "libraries", len(w.libs), "folders", folders)
	}
}

// pathOf returns the path the library had at the last load.
func (w *Watcher) pathOf(id int64) string {
	for _, l := range w.libs {
		if l.ID == id {
			return l.Path
		}
	}
	return ""
}
