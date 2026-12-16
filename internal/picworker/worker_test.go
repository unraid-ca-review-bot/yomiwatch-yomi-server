package picworker

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/yomiwatch/yomi-server/internal/db"
	"github.com/yomiwatch/yomi-server/internal/hw"
	"github.com/yomiwatch/yomi-server/internal/picturetext"
	"github.com/yomiwatch/yomi-server/internal/proccost"
	"github.com/yomiwatch/yomi-server/internal/subsettings"
)

const probeJSON = `{"format":{"format_name":"matroska,webm","duration":"600.0"},"streams":[
{"index":0,"codec_type":"video","codec_name":"h264","width":1920,"height":1080}]}`

// fakeAnalyse records the paths it gets and answers from its maps.
type fakeAnalyse struct {
	mu      sync.Mutex
	calls   []string
	devices []string // the GPU device of each call ("" = software)
	ranges  map[string][]picturetext.Range
	fail    map[string]bool
	cost    map[string]proccost.Cost        // recorded as the ffmpeg run's cost
	block   func(ctx context.Context) error // when set, called instead
}

func (f *fakeAnalyse) analyse(ctx context.Context, path string, _ float64, device string) ([]picturetext.Range, error) {
	f.mu.Lock()
	f.calls = append(f.calls, path)
	f.devices = append(f.devices, device)
	block, r, fail, cost := f.block, f.ranges[path], f.fail[path], f.cost[path]
	f.mu.Unlock()
	proccost.Record(ctx, cost)
	if block != nil {
		return nil, block(ctx)
	}
	if fail {
		return nil, errors.New("ffmpeg failed")
	}
	return r, nil
}

func (f *fakeAnalyse) called() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func (f *fakeAnalyse) reset() {
	f.mu.Lock()
	f.calls = nil
	f.mu.Unlock()
}

type env struct {
	t   *testing.T
	ctx context.Context
	db  *sql.DB
	w   *Worker
	fa  *fakeAnalyse
	now time.Time
	lib int64
}

func newEnv(t *testing.T) *env {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "yomi.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	e := &env{t: t, ctx: context.Background(), db: d, now: time.Now().Truncate(time.Second),
		fa: &fakeAnalyse{ranges: map[string][]picturetext.Range{}, fail: map[string]bool{}}}
	r := e.exec(`INSERT INTO libraries(kind, path) VALUES('movies', '/media')`)
	e.lib, _ = r.LastInsertId()
	e.w = New(Config{DB: d, Analyse: e.fa.analyse,
		MetadataLanguage: func(context.Context) string { return "nl-NL" },
		Logger:           slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return e.now }})
	return e
}

func (e *env) exec(q string, args ...any) sql.Result {
	e.t.Helper()
	r, err := e.db.Exec(q, args...)
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

func (e *env) set(k, v string) {
	e.t.Helper()
	e.exec(`INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, v)
}

// movie adds a movie with one file; subLangs is files.sub_langs, added
// Unix seconds.
func (e *env) movie(name, subLangs string, added int64) (itemID, fileID int64) {
	e.t.Helper()
	r := e.exec(`INSERT INTO items(kind, library_id, title, added_at) VALUES('movie', ?, ?, ?)`, e.lib, name, added)
	itemID, _ = r.LastInsertId()
	r = e.exec(`INSERT INTO files(item_id, path, size, mtime, probe_json, sub_langs, video_width) VALUES(?, ?, 5, 7, ?, ?, 1920)`,
		itemID, "/media/"+name, probeJSON, subLangs)
	fileID, _ = r.LastInsertId()
	return itemID, fileID
}

func (e *env) wake() {
	e.t.Helper()
	e.w.round(e.ctx)
}

func (e *env) result(fileID int64) string {
	e.t.Helper()
	var r string
	err := e.db.QueryRow(`SELECT result FROM picture_text WHERE file_id = ?`, fileID).Scan(&r)
	if errors.Is(err, sql.ErrNoRows) {
		return ""
	}
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

func TestPicksFilesWithWantedSubtitle(t *testing.T) {
	e := newEnv(t)
	e.movie("Embedded", ",nl,", 10)
	_, sidecar := e.movie("Sidecar", "", 20)
	e.exec(`INSERT INTO subtitles(file_id, kind, path, language) VALUES(?, 'download', '/media/Sidecar.nl.srt', 'nl')`, sidecar)
	_, de := e.movie("German", ",de,", 30)
	e.exec(`INSERT INTO subtitles(file_id, kind, path, language, status) VALUES(?, 'download', '/media/German.nl.srt', 'nl', 'out_of_sync')`, de)
	e.wake()
	if got, want := e.fa.called(), []string{"/media/Sidecar", "/media/Embedded"}; !slices.Equal(got, want) {
		t.Fatalf("analysed %v, want %v", got, want)
	}
}

func TestStoresRanges(t *testing.T) {
	e := newEnv(t)
	_, f := e.movie("A", ",nl,", 10)
	want := []picturetext.Range{{FromMs: 1000, ToMs: 2500}, {FromMs: 60000, ToMs: 61250}}
	e.fa.ranges["/media/A"] = want
	if _, ok, err := Ranges(e.ctx, e.db, f); err != nil || ok {
		t.Fatalf("before: ok %v, %v", ok, err)
	}
	e.wake()
	got, ok, err := Ranges(e.ctx, e.db, f)
	if err != nil || !ok || !slices.Equal(got, want) {
		t.Fatalf("Ranges = %v, %v, %v", got, ok, err)
	}
}

func TestNoTextStoresEmpty(t *testing.T) {
	e := newEnv(t)
	_, f := e.movie("A", ",nl,", 10)
	e.wake()
	if r := e.result(f); r != "ok" {
		t.Fatalf("result %q", r)
	}
	got, ok, err := Ranges(e.ctx, e.db, f)
	if err != nil || !ok || len(got) != 0 {
		t.Fatalf("Ranges = %v, %v, %v", got, ok, err)
	}
	e.fa.reset()
	e.now = e.now.Add(48 * time.Hour)
	e.wake()
	if c := e.fa.called(); len(c) != 0 {
		t.Fatalf("analysed again: %v", c)
	}
}

func TestAnalyseErrorIsRetriedLater(t *testing.T) {
	e := newEnv(t)
	_, a := e.movie("A", ",nl,", 20)
	_, b := e.movie("B", ",nl,", 10)
	e.fa.fail["/media/A"] = true
	e.wake()
	if r := e.result(a); r != "error" {
		t.Fatalf("failing file: result %q", r)
	}
	if r := e.result(b); r != "ok" {
		t.Fatalf("next file: result %q", r)
	}
	if _, ok, err := Ranges(e.ctx, e.db, a); err != nil || ok {
		t.Fatalf("Ranges of the failed file: ok %v, %v", ok, err)
	}
	e.fa.reset()
	e.fa.fail = map[string]bool{}
	e.now = e.now.Add(23 * time.Hour)
	e.wake()
	if c := e.fa.called(); len(c) != 0 {
		t.Fatalf("retried too soon: %v", c)
	}
	e.now = e.now.Add(2 * time.Hour)
	e.wake()
	if c := e.fa.called(); !slices.Equal(c, []string{"/media/A"}) {
		t.Fatalf("retried %v", c)
	}
	if r := e.result(a); r != "ok" {
		t.Fatalf("after the retry: result %q", r)
	}
}

func TestChangedFileIsAnalysedAgain(t *testing.T) {
	e := newEnv(t)
	_, f := e.movie("A", ",nl,", 10)
	e.fa.ranges["/media/A"] = []picturetext.Range{{FromMs: 0, ToMs: 1000}}
	e.wake()
	e.exec(`UPDATE files SET size = 6 WHERE id = ?`, f)
	if _, ok, err := Ranges(e.ctx, e.db, f); err != nil || ok {
		t.Fatalf("changed file: ok %v, %v", ok, err)
	}
	e.fa.reset()
	e.fa.ranges["/media/A"] = []picturetext.Range{{FromMs: 5000, ToMs: 6000}}
	e.wake()
	if c := e.fa.called(); !slices.Equal(c, []string{"/media/A"}) {
		t.Fatalf("analysed %v", c)
	}
	got, ok, err := Ranges(e.ctx, e.db, f)
	if err != nil || !ok || !slices.Equal(got, []picturetext.Range{{FromMs: 5000, ToMs: 6000}}) {
		t.Fatalf("Ranges = %v, %v, %v", got, ok, err)
	}
}

func TestSwitchOffStopsAnalysis(t *testing.T) {
	e := newEnv(t)
	_, f := e.movie("A", ",nl,", 10)
	e.set(subsettings.KeyPictureText, "off")
	e.wake()
	if c := e.fa.called(); len(c) != 0 {
		t.Fatalf("analysed while off: %v", c)
	}

	e.set(subsettings.KeyPictureText, "on")
	e.w.watchEvery = 10 * time.Millisecond
	cancelled := false
	e.fa.block = func(ctx context.Context) error {
		e.set(subsettings.KeyPictureText, "off")
		select {
		case <-ctx.Done():
			cancelled = true
			return ctx.Err()
		case <-time.After(5 * time.Second):
			return nil
		}
	}
	e.wake()
	if !cancelled {
		t.Fatal("the analysis was not cancelled")
	}
	if r := e.result(f); r != "" {
		t.Fatalf("stored %q", r)
	}
}

func TestWaitsWhileWatching(t *testing.T) {
	e := newEnv(t)
	item, f := e.movie("A", ",nl,", 10)
	r := e.exec(`INSERT INTO profiles(name) VALUES('P')`)
	profile, _ := r.LastInsertId()
	e.exec(`INSERT INTO progress(profile_id, item_id, position_s, updated_at) VALUES(?, ?, 100, ?)`,
		profile, item, e.now.Add(-10*time.Second).Unix())
	e.wake()
	if c := e.fa.called(); len(c) != 0 {
		t.Fatalf("analysed while watching: %v", c)
	}
	e.now = e.now.Add(2 * time.Minute)
	e.wake()
	if r := e.result(f); r != "ok" {
		t.Fatalf("after watching: result %q", r)
	}
}

func TestStatusCounts(t *testing.T) {
	e := newEnv(t)
	e.movie("A", ",nl,", 10)
	e.movie("B", ",nl,", 20)
	e.movie("German", ",de,", 30)
	e.fa.fail["/media/B"] = true
	checked, total, err := e.w.Status(e.ctx)
	if err != nil || checked != 0 || total != 2 {
		t.Fatalf("before: %d of %d, %v", checked, total, err)
	}
	e.wake()
	// B could not be read: looked at, so it counts as checked too.
	checked, total, err = e.w.Status(e.ctx)
	if err != nil || checked != 2 || total != 2 {
		t.Fatalf("after: %d of %d, %v", checked, total, err)
	}
	// A changed file is not checked until it is analysed again.
	e.exec(`UPDATE files SET size = size + 1 WHERE path = '/media/A'`)
	checked, total, err = e.w.Status(e.ctx)
	if err != nil || checked != 1 || total != 2 {
		t.Fatalf("after a change: %d of %d, %v", checked, total, err)
	}
}

func TestVideoStartOffset(t *testing.T) {
	for _, c := range []struct {
		probe string
		want  int64
	}{
		{probeJSON, 0},
		{``, 0},
		{`{"format":{"start_time":"1.400000"},"streams":[{"codec_type":"audio","start_time":"1.400000"},
			{"codec_type":"video","start_time":"2.400000"}]}`, 1000},
		{`{"format":{"start_time":"0.000000"},"streams":[{"codec_type":"video","start_time":"0.500000","disposition":{"attached_pic":0}}]}`, 500},
		{`{"format":{"start_time":"1.0"},"streams":[{"codec_type":"video","start_time":"0.5"}]}`, 0},
	} {
		if got := videoStartMs(c.probe); got != c.want {
			t.Errorf("%s: %d, want %d", c.probe, got, c.want)
		}
	}
}

func TestRangesCountFromTheVideoStart(t *testing.T) {
	e := newEnv(t)
	_, f := e.movie("A", ",nl,", 10)
	e.exec(`UPDATE files SET probe_json = ? WHERE id = ?`,
		`{"format":{"duration":"600.0","start_time":"0.000000"},"streams":[{"codec_type":"video","start_time":"1.000000"}]}`, f)
	e.fa.ranges["/media/A"] = []picturetext.Range{{FromMs: 1000, ToMs: 2500}}
	e.wake()
	got, ok, err := Ranges(e.ctx, e.db, f)
	if err != nil || !ok || !slices.Equal(got, []picturetext.Range{{FromMs: 2000, ToMs: 3500}}) {
		t.Fatalf("Ranges = %v, %v, %v", got, ok, err)
	}
}

func TestTimeLimitPerFile(t *testing.T) {
	e := newEnv(t)
	_, a := e.movie("A", ",nl,", 20)
	_, b := e.movie("B", ",nl,", 10)
	var gotDur float64
	e.w.fileLimit = func(durationS float64) time.Duration {
		gotDur = durationS
		return 20 * time.Millisecond
	}
	e.fa.block = func(ctx context.Context) error {
		e.fa.mu.Lock()
		first := len(e.fa.calls) == 1
		e.fa.mu.Unlock()
		if !first {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
			return nil
		}
	}
	e.wake()
	if gotDur != 600 {
		t.Fatalf("limit for a duration of %v s", gotDur)
	}
	if r := e.result(a); r != "error" {
		t.Fatalf("stalled file: result %q", r)
	}
	if r := e.result(b); r != "ok" {
		t.Fatalf("next file: result %q", r)
	}
}

func TestFileLimit(t *testing.T) {
	for _, c := range []struct {
		dur  float64
		want time.Duration
	}{{0, 30 * time.Minute}, {600, 30 * time.Minute}, {7200, 4 * time.Hour}} {
		if got := fileLimit(c.dur); got != c.want {
			t.Errorf("%v s: %v, want %v", c.dur, got, c.want)
		}
	}
}

func TestWatchingStopsAnalysis(t *testing.T) {
	e := newEnv(t)
	item, f := e.movie("A", ",nl,", 10)
	e.w.watchEvery = 10 * time.Millisecond
	cancelled := false
	e.fa.block = func(ctx context.Context) error {
		r := e.exec(`INSERT INTO profiles(name) VALUES('P')`)
		profile, _ := r.LastInsertId()
		e.exec(`INSERT INTO progress(profile_id, item_id, position_s, updated_at) VALUES(?, ?, 100, ?)`,
			profile, item, e.now.Unix())
		select {
		case <-ctx.Done():
			cancelled = true
			return ctx.Err()
		case <-time.After(5 * time.Second):
			return nil
		}
	}
	e.wake()
	if !cancelled {
		t.Fatal("the analysis was not cancelled")
	}
	if r := e.result(f); r != "" {
		t.Fatalf("stored %q", r)
	}
}

// The GPU decodes for the analysis when the hardware test found it decodes
// the file's codec; otherwise the software does.
func TestAnalysisDecodesOnTheGPU(t *testing.T) {
	for name, tc := range map[string]struct {
		hw   hw.Hardware
		want string
	}{
		"decodes h264": {hw.Hardware{Kind: "vaapi", Device: "/dev/dri/renderD128", Decode: []string{"h264"}}, "/dev/dri/renderD128"},
		"not h264":     {hw.Hardware{Kind: "vaapi", Device: "/dev/dri/renderD128", Decode: []string{"hevc"}}, ""},
		"no gpu":       {hw.Hardware{Kind: "cpu"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.w.cfg.Hardware = func() hw.Hardware { return tc.hw }
			e.movie("A", ",nl,", 10)
			e.wake()
			if got := e.fa.devices; len(got) != 1 || got[0] != tc.want {
				t.Fatalf("devices %q, want %q", got, tc.want)
			}
		})
	}
}

// logLines are the JSON log lines in b with message msg.
func logLines(t *testing.T, b *bytes.Buffer, msg string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, l := range bytes.Split(bytes.TrimSpace(b.Bytes()), []byte("\n")) {
		var m map[string]any
		if err := json.Unmarshal(l, &m); err != nil {
			t.Fatalf("log line %q: %v", l, err)
		}
		if m["msg"] == msg {
			out = append(out, m)
		}
	}
	return out
}

// The summary line carries what the ffmpeg runs of the round cost; a file
// that took Heavy CPU time or more gets an Info line of its own, a light
// one a Debug line.
func TestLogsTheCostOfTheAnalysis(t *testing.T) {
	e := newEnv(t)
	var buf bytes.Buffer
	e.w.log = slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	_, light := e.movie("Light", ",nl,", 10)
	_, heavy := e.movie("Heavy", ",nl,", 20)
	e.fa.cost = map[string]proccost.Cost{
		"/media/Light": {Wall: 2 * time.Second, CPU: 3 * time.Second},
		"/media/Heavy": {Wall: 20 * time.Minute, CPU: proccost.Heavy},
	}
	e.wake()
	sum := logLines(t, &buf, "picture text analysed")
	if len(sum) != 1 {
		t.Fatalf("summary lines: %v", sum)
	}
	if got, want := sum[0]["ms"], float64(20*60*1000+2000); got != want {
		t.Errorf("ms = %v, want %v", got, want)
	}
	if got, want := sum[0]["cpuMs"], float64(proccost.Heavy.Milliseconds()+3000); got != want {
		t.Errorf("cpuMs = %v, want %v", got, want)
	}
	files := logLines(t, &buf, "picture text of a file analysed")
	if len(files) != 2 {
		t.Fatalf("file lines: %v", files)
	}
	for _, f := range files {
		want := map[string]any{"/media/Heavy": "INFO", "/media/Light": "DEBUG"}[f["path"].(string)]
		if f["level"] != want {
			t.Errorf("%v: level %v, want %v", f["path"], f["level"], want)
		}
		id := map[string]int64{"/media/Heavy": heavy, "/media/Light": light}[f["path"].(string)]
		if f["file"] != float64(id) {
			t.Errorf("%v: file %v, want %d", f["path"], f["file"], id)
		}
	}
}
