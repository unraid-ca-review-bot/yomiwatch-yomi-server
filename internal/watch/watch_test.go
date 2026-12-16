package watch

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
)

const (
	quiet   = 100 * time.Millisecond
	maxWait = 1 * time.Second
)

// recorder is a slog handler that keeps every record.
type recorder struct {
	mu   sync.Mutex
	recs []slog.Record
}

func (r *recorder) Enabled(context.Context, slog.Level) bool { return true }
func (r *recorder) WithAttrs([]slog.Attr) slog.Handler       { return r }
func (r *recorder) WithGroup(string) slog.Handler            { return r }
func (r *recorder) Handle(_ context.Context, rec slog.Record) error {
	r.mu.Lock()
	r.recs = append(r.recs, rec)
	r.mu.Unlock()
	return nil
}

func (r *recorder) count(msg string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, rec := range r.recs {
		if rec.Message == msg {
			n++
		}
	}
	return n
}

func (r *recorder) warns() []slog.Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []slog.Record
	for _, rec := range r.recs {
		if rec.Level == slog.LevelWarn {
			out = append(out, rec)
		}
	}
	return out
}

type harness struct {
	scans  chan int64
	rec    *recorder
	cancel context.CancelFunc
	done   chan struct{}
	w      *Watcher
}

// start runs a watcher and waits until it has loaded the libraries.
func start(t *testing.T, libs func(context.Context) ([]Library, error), scan func(int64) bool) *harness {
	t.Helper()
	h := &harness{scans: make(chan int64, 100), rec: &recorder{}, done: make(chan struct{})}
	if scan == nil {
		scan = func(int64) bool { return false }
	}
	h.w = New(libs, func(_ context.Context, id int64) bool {
		h.scans <- id
		return scan(id)
	}, slog.New(h.rec), Options{Quiet: quiet, MaxWait: maxWait})
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	go func() { h.w.Run(ctx); close(h.done) }()
	t.Cleanup(func() { cancel(); <-h.done })
	h.waitLoads(t, 1)
	return h
}

// waitLoads waits until the watcher has loaded n times.
func (h *harness) waitLoads(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for h.rec.count("library watcher started")+h.rec.count("library watcher reloaded") < n {
		if time.Now().After(deadline) {
			t.Fatalf("watcher did not load %d times", n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func fixed(libs ...Library) func(context.Context) ([]Library, error) {
	return func(context.Context) ([]Library, error) { return libs, nil }
}

func waitScan(t *testing.T, ch chan int64, want int64, within time.Duration) {
	t.Helper()
	select {
	case got := <-ch:
		if got != want {
			t.Fatalf("scanned library %d, want %d", got, want)
		}
	case <-time.After(within):
		t.Fatalf("no scan of library %d within %v", want, within)
	}
}

func noScan(t *testing.T, ch chan int64, during time.Duration) {
	t.Helper()
	select {
	case got := <-ch:
		t.Fatalf("unexpected scan of library %d", got)
	case <-time.After(during):
	}
}

func mkdirs(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func write(t *testing.T, path string, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func twoLibs(t *testing.T) (root string, l1, l2 Library) {
	t.Helper()
	root = t.TempDir()
	l1 = Library{ID: 1, Path: filepath.Join(root, "lib1")}
	l2 = Library{ID: 2, Path: filepath.Join(root, "lib2")}
	mkdirs(t, l1.Path, l2.Path)
	return
}

func TestFileAdded(t *testing.T) {
	_, l1, l2 := twoLibs(t)
	mkdirs(t, filepath.Join(l1.Path, "Show", "Season 1"))
	h := start(t, fixed(l1, l2), nil)
	write(t, filepath.Join(l1.Path, "Show", "Season 1", "a.mkv"), "x")
	waitScan(t, h.scans, 1, 2*time.Second)
	noScan(t, h.scans, 500*time.Millisecond)
}

func TestBurstIsOneScan(t *testing.T) {
	_, l1, _ := twoLibs(t)
	h := start(t, fixed(l1), nil)
	var last time.Time
	for i := range 20 {
		write(t, filepath.Join(l1.Path, "f"+strconv.Itoa(i)+".mkv"), "x")
		last = time.Now()
		time.Sleep(10 * time.Millisecond)
	}
	waitScan(t, h.scans, 1, 2*time.Second)
	if d := time.Since(last); d < quiet {
		t.Fatalf("scanned %v after the last write, want at least %v", d, quiet)
	}
	noScan(t, h.scans, 500*time.Millisecond)
}

func TestMaxWait(t *testing.T) {
	_, l1, _ := twoLibs(t)
	f := filepath.Join(l1.Path, "big.mkv")
	write(t, f, "x")
	h := start(t, fixed(l1), nil)
	first := time.Now()
	stop := time.After(2 * time.Second)
	tick := time.NewTicker(30 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case id := <-h.scans:
			if id != 1 {
				t.Fatalf("scanned library %d", id)
			}
			if d := time.Since(first); d > maxWait+300*time.Millisecond {
				t.Fatalf("first scan after %v, want within %v", d, maxWait+300*time.Millisecond)
			}
			return
		case <-stop:
			t.Fatal("no scan while writing continued")
		case <-tick.C:
			fh, err := os.OpenFile(f, os.O_APPEND|os.O_WRONLY, 0o644)
			if err != nil {
				t.Fatal(err)
			}
			fh.WriteString("x")
			fh.Close()
		}
	}
}

func TestMovedInTree(t *testing.T) {
	root, l1, _ := twoLibs(t)
	season := filepath.Join(root, "outside", "Show", "Season 1")
	mkdirs(t, season)
	write(t, filepath.Join(season, "a.mkv"), "x")
	h := start(t, fixed(l1), nil)
	if err := os.Rename(filepath.Join(root, "outside", "Show"), filepath.Join(l1.Path, "Show")); err != nil {
		t.Fatal(err)
	}
	waitScan(t, h.scans, 1, 2*time.Second)
	noScan(t, h.scans, 300*time.Millisecond)
	write(t, filepath.Join(l1.Path, "Show", "Season 1", "b.mkv"), "x")
	waitScan(t, h.scans, 1, 2*time.Second)
}

func TestFolderRemoved(t *testing.T) {
	_, l1, _ := twoLibs(t)
	mkdirs(t, filepath.Join(l1.Path, "Show", "Season 1"))
	write(t, filepath.Join(l1.Path, "Show", "Season 1", "a.mkv"), "x")
	h := start(t, fixed(l1), nil)
	if err := os.RemoveAll(filepath.Join(l1.Path, "Show")); err != nil {
		t.Fatal(err)
	}
	waitScan(t, h.scans, 1, 2*time.Second)
	if w := h.rec.warns(); len(w) != 0 {
		t.Fatalf("unexpected warnings: %v", w[0].Message)
	}
}

func TestBusyRetries(t *testing.T) {
	_, l1, _ := twoLibs(t)
	var mu sync.Mutex
	calls := 0
	h := start(t, fixed(l1), func(int64) bool {
		mu.Lock()
		defer mu.Unlock()
		calls++
		return calls == 1
	})
	write(t, filepath.Join(l1.Path, "a.mkv"), "x")
	waitScan(t, h.scans, 1, 2*time.Second)
	t0 := time.Now()
	waitScan(t, h.scans, 1, 2*time.Second)
	if d := time.Since(t0); d < quiet/2 {
		t.Fatalf("retry after %v, want about %v", d, quiet)
	}
	noScan(t, h.scans, 500*time.Millisecond)
}

func TestReload(t *testing.T) {
	_, l1, l2 := twoLibs(t)
	var mu sync.Mutex
	list := []Library{l1}
	h := start(t, func(context.Context) ([]Library, error) {
		mu.Lock()
		defer mu.Unlock()
		return append([]Library(nil), list...), nil
	}, nil)

	mu.Lock()
	list = []Library{l1, l2}
	mu.Unlock()
	h.w.Reload()
	h.waitLoads(t, 2)
	write(t, filepath.Join(l2.Path, "a.mkv"), "x")
	waitScan(t, h.scans, 2, 2*time.Second)

	mu.Lock()
	list = []Library{l2}
	mu.Unlock()
	h.w.Reload()
	h.waitLoads(t, 3)
	write(t, filepath.Join(l1.Path, "a.mkv"), "x")
	noScan(t, h.scans, 500*time.Millisecond)
}

func TestMissingLibrary(t *testing.T) {
	root := t.TempDir()
	l1 := Library{ID: 1, Path: filepath.Join(root, "missing")}
	l2 := Library{ID: 2, Path: filepath.Join(root, "lib2")}
	mkdirs(t, l2.Path)
	h := start(t, fixed(l1, l2), nil)
	w := h.rec.warns()
	if len(w) != 1 {
		t.Fatalf("got %d warnings, want 1", len(w))
	}
	var lib int64 = -1
	w[0].Attrs(func(a slog.Attr) bool {
		if a.Key == "library" {
			lib = a.Value.Int64()
		}
		return true
	})
	if lib != 1 {
		t.Fatalf("warning names library %d, want 1", lib)
	}
	write(t, filepath.Join(l2.Path, "a.mkv"), "x")
	waitScan(t, h.scans, 2, 2*time.Second)
}

func TestStops(t *testing.T) {
	_, l1, _ := twoLibs(t)
	h := start(t, fixed(l1), nil)
	write(t, filepath.Join(l1.Path, "a.mkv"), "x")
	h.cancel()
	select {
	case <-h.done:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("Run did not return within 200ms")
	}
	noScan(t, h.scans, 300*time.Millisecond)
}

func TestMovedOut(t *testing.T) {
	root, l1, _ := twoLibs(t)
	season := filepath.Join(l1.Path, "Show", "Season 1")
	mkdirs(t, season, filepath.Join(root, "trash"))
	h := start(t, fixed(l1), nil)
	if err := os.Rename(filepath.Join(l1.Path, "Show"), filepath.Join(root, "trash", "Show")); err != nil {
		t.Fatal(err)
	}
	waitScan(t, h.scans, 1, 2*time.Second)
	noScan(t, h.scans, 300*time.Millisecond)
	write(t, filepath.Join(root, "trash", "Show", "Season 1", "x.mkv"), "x")
	noScan(t, h.scans, 500*time.Millisecond)
	mkdirs(t, season)
	waitScan(t, h.scans, 1, 2*time.Second)
	noScan(t, h.scans, 300*time.Millisecond)
	write(t, filepath.Join(season, "a.mkv"), "x")
	waitScan(t, h.scans, 1, 2*time.Second)
}

func TestSymlinkedLibraryRoot(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "real")
	mkdirs(t, filepath.Join(target, "Show"))
	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	h := start(t, fixed(Library{ID: 1, Path: link}), nil)
	if w := h.rec.warns(); len(w) != 0 {
		t.Fatalf("warnings: %v", w)
	}
	write(t, filepath.Join(target, "a.mkv"), "x")
	waitScan(t, h.scans, 1, 2*time.Second)
	write(t, filepath.Join(target, "Show", "b.mkv"), "x")
	waitScan(t, h.scans, 1, 2*time.Second)
}

func TestWatchDroppedBehindItsBack(t *testing.T) {
	_, l1, _ := twoLibs(t)
	h := start(t, fixed(l1), nil)
	if err := h.w.fsw.Remove(l1.Path); err != nil { // like an unmount
		t.Fatal(err)
	}
	write(t, filepath.Join(l1.Path, "a.mkv"), "x")
	noScan(t, h.scans, 300*time.Millisecond)
	h.w.Reload()
	h.waitLoads(t, 2)
	write(t, filepath.Join(l1.Path, "b.mkv"), "x")
	waitScan(t, h.scans, 1, 2*time.Second)
}

// A library counts as covered when all its folders are watched and its file
// system reports changes; then the periodic full scan can be rare.
func TestCovered(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good")
	nfs := filepath.Join(dir, "nfs")
	os.MkdirAll(filepath.Join(good, "Dune (2021)"), 0o755)
	os.MkdirAll(nfs, 0o755)
	missing := filepath.Join(dir, "missing") // cannot be watched
	rec := &recorder{}
	w := New(fixed(Library{ID: 1, Path: good}, Library{ID: 2, Path: nfs}, Library{ID: 3, Path: missing}),
		func(context.Context, int64) bool { return false }, slog.New(rec),
		Options{Quiet: quiet, MaxWait: maxWait, Reports: func(p string) bool { return p != nfs }})
	if w.Covered(1) {
		t.Fatal("covered before the watcher runs")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(2 * time.Second)
	for !w.Covered(1) {
		if time.Now().After(deadline) {
			t.Fatal("library 1 not covered")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if w.Covered(2) || w.Covered(3) || w.Covered(4) {
		t.Errorf("covered: nfs %v, missing %v, unknown %v", w.Covered(2), w.Covered(3), w.Covered(4))
	}
}

// After an overflow events were lost, also of new folders: every library is
// scanned and the folders are walked again at once.
func TestOverflowReloads(t *testing.T) {
	_, l1, _ := twoLibs(t)
	h := start(t, fixed(l1), nil)
	h.w.errs <- fsnotify.ErrEventOverflow
	h.waitLoads(t, 2)
	waitScan(t, h.scans, l1.ID, 2*time.Second)
}

// Without a change the watches are reloaded once a day, not every 15
// minutes: each reload walks every folder of every library.
func TestReloadOnceADay(t *testing.T) {
	w := New(fixed(), func(context.Context, int64) bool { return false }, slog.New(slog.DiscardHandler), Options{})
	if w.o.Reload != 24*time.Hour {
		t.Fatalf("reload every %v", w.o.Reload)
	}
}
