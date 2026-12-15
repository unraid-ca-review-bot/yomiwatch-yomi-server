package logfile

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time  { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) set(t time.Time) { c.mu.Lock(); c.t = t; c.mu.Unlock() }

func files(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	slices.Sort(out)
	return out
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Lines go to the file of the day, in local time; at midnight a new file
// starts.
func TestFilePerDay(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs") // created on the first line
	ams, _ := time.LoadLocation("Europe/Amsterdam")
	c := &clock{t: time.Date(2026, 12, 15, 23, 59, 0, 0, ams)}
	w := New(dir, 7, ams, c.now)
	defer w.Close()
	w.Write([]byte("one\n"))
	c.set(time.Date(2026, 12, 16, 0, 0, 1, 0, ams))
	w.Write([]byte("two\n"))
	w.Write([]byte("three\n"))
	if got := files(t, dir); !slices.Equal(got, []string{"yomi-2026-12-15.log", "yomi-2026-12-16.log"}) {
		t.Fatalf("files %v", got)
	}
	if s := read(t, filepath.Join(dir, "yomi-2026-12-16.log")); s != "two\nthree\n" {
		t.Errorf("16th: %q", s)
	}
	// 23:30 UTC on the 15th is already the 16th in Amsterdam.
	c.set(time.Date(2026, 12, 15, 23, 30, 0, 0, time.UTC))
	w.Write([]byte("four\n"))
	if s := read(t, filepath.Join(dir, "yomi-2026-12-16.log")); !strings.HasSuffix(s, "four\n") {
		t.Errorf("local day: %q", s)
	}
}

// Today and the keep days before it stay; older log files go, on start and
// at each new day. Other files are left alone.
func TestKeepsDays(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"yomi-2026-12-01.log", "yomi-2026-12-07.log", "yomi-2026-12-08.log", "yomi-2026-12-14.log", "notes.txt", "yomi-x.log"} {
		os.WriteFile(filepath.Join(dir, n), []byte("x\n"), 0o644)
	}
	c := &clock{t: time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)}
	w := New(dir, 7, time.UTC, c.now)
	defer w.Close()
	w.Write([]byte("a\n"))
	if got := files(t, dir); !slices.Equal(got, []string{"notes.txt", "yomi-2026-12-08.log", "yomi-2026-12-14.log", "yomi-2026-12-15.log", "yomi-x.log"}) {
		t.Fatalf("after start: %v", got)
	}
	c.set(time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC))
	w.Write([]byte("b\n"))
	if got := files(t, dir); !slices.Equal(got, []string{"notes.txt", "yomi-2026-12-14.log", "yomi-2026-12-15.log", "yomi-2026-12-16.log", "yomi-x.log"}) {
		t.Fatalf("next day: %v", got)
	}
}

// A restart on the same day appends to that day's file.
func TestAppends(t *testing.T) {
	dir := t.TempDir()
	c := &clock{t: time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)}
	w := New(dir, 7, time.UTC, c.now)
	w.Write([]byte("a\n"))
	w.Close()
	w = New(dir, 7, time.UTC, c.now)
	w.Write([]byte("b\n"))
	w.Close()
	if s := read(t, filepath.Join(dir, "yomi-2026-12-15.log")); s != "a\nb\n" {
		t.Fatalf("%q", s)
	}
}

// A write that cannot reach the file does not fail the caller (the log
// also goes elsewhere); it is tried again on the next write.
func TestUnwritableDirIsNotAnError(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	os.WriteFile(file, nil, 0o644)
	c := &clock{t: time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)}
	w := New(filepath.Join(file, "logs"), 7, time.UTC, c.now) // a file where the folder should be
	defer w.Close()
	if n, err := w.Write([]byte("a\n")); n != 2 || err != nil {
		t.Fatalf("n %d err %v", n, err)
	}
}

// Writes from several goroutines each stay one whole line.
func TestConcurrentLines(t *testing.T) {
	dir := t.TempDir()
	c := &clock{t: time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)}
	w := New(dir, 7, time.UTC, c.now)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				w.Write([]byte(strings.Repeat("x", 100) + "\n"))
			}
		}()
	}
	wg.Wait()
	w.Close()
	for _, l := range strings.Split(strings.TrimSuffix(read(t, filepath.Join(dir, "yomi-2026-12-15.log")), "\n"), "\n") {
		if len(l) != 100 {
			t.Fatalf("broken line %q", l)
		}
	}
}
