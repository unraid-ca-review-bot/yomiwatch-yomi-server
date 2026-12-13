package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"sync"
	"testing"

	"github.com/yomiwatch/yomi-server/internal/providers"
	"github.com/yomiwatch/yomi-server/internal/segsettings"
	"github.com/yomiwatch/yomi-server/internal/subprovider"
)

type fakeSegments struct {
	mu     sync.Mutex
	status segsettings.Status
	queued []int64
}

func (f *fakeSegments) Status(context.Context) (segsettings.Status, error) { return f.status, nil }
func (f *fakeSegments) Queue(id int64) {
	f.mu.Lock()
	f.queued = append(f.queued, id)
	f.mu.Unlock()
}

func (f *fakeSegments) queue() []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]int64(nil), f.queued...)
}

// segmentsEnv has TheIntroDB as an extra provider; f nil: no segment worker.
func segmentsEnv(t *testing.T, f *fakeSegments) *env { return segmentsEnvAudio(t, f, true) }

// segmentsEnvAudio is segmentsEnv with ffmpeg having Chromaprint or not.
func segmentsEnvAudio(t *testing.T, f *fakeSegments, audio bool) *env {
	t.Helper()
	return newEnv(t, func(c *Config) {
		c.AudioAvailable = audio
		c.Providers = []providers.Entry{{ID: "theintrodb", Name: "TheIntroDB", Kind: providers.KindSegments,
			Fields: []subprovider.Field{{Name: "apiKey", Secret: true, Optional: true, Max: 256}}, Removable: true,
			DefaultAdded: func(providers.Getter) bool { return true }}}
		if f != nil {
			c.SegmentService = f
		}
	})
}

type segmentSourceOut struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Avail   bool   `json:"available"`
}

func TestSegmentSourcesGet(t *testing.T) {
	e := segmentsEnv(t, &fakeSegments{})
	w := e.adminDo("GET", "/segments/sources", nil)
	wantStatus(t, w, 200)
	want := []segmentSourceOut{{"chapters", "Chapters", true, true}, {"theintrodb", "TheIntroDB", true, true}, {"audio", "Audio analysis", true, true}}
	if got := decodeBody[[]segmentSourceOut](t, w); !reflect.DeepEqual(got, want) {
		t.Fatalf("sources = %+v", got)
	}
}

func TestSegmentSourcesPut(t *testing.T) {
	e := segmentsEnv(t, nil)
	w := e.adminDo("PUT", "/segments/sources", map[string]any{"order": []string{"theintrodb"}, "enabled": map[string]bool{"chapters": false}})
	wantStatus(t, w, 200)
	want := []segmentSourceOut{{"theintrodb", "TheIntroDB", true, true}, {"chapters", "Chapters", false, true}, {"audio", "Audio analysis", true, true}}
	if got := decodeBody[[]segmentSourceOut](t, w); !reflect.DeepEqual(got, want) {
		t.Fatalf("answer = %+v", got)
	}
	if got := decodeBody[[]segmentSourceOut](t, e.adminDo("GET", "/segments/sources", nil)); !reflect.DeepEqual(got, want) {
		t.Fatalf("sources = %+v", got)
	}
	// Only the switch: the order stays.
	w = e.adminDo("PUT", "/segments/sources", map[string]any{"enabled": map[string]bool{"theintrodb": false}})
	wantStatus(t, w, 200)
	want = []segmentSourceOut{{"theintrodb", "TheIntroDB", false, true}, {"chapters", "Chapters", false, true}, {"audio", "Audio analysis", true, true}}
	if got := decodeBody[[]segmentSourceOut](t, w); !reflect.DeepEqual(got, want) {
		t.Fatalf("answer = %+v", got)
	}
	for _, body := range []map[string]any{
		{"order": []string{"tmdb"}}, {"order": []string{"zzz"}}, {"enabled": map[string]bool{"zzz": true}},
	} {
		w = e.adminDo("PUT", "/segments/sources", body)
		wantStatus(t, w, 400)
		wantError(t, w, "unknown_provider")
	}
	// Removed: not listed, and not to be switched on.
	wantStatus(t, e.adminDo("DELETE", "/providers/theintrodb", nil), http.StatusNoContent)
	w = e.adminDo("PUT", "/segments/sources", map[string]any{"enabled": map[string]bool{"theintrodb": true}})
	wantStatus(t, w, 400)
	wantError(t, w, "provider_not_added")
	w = e.adminDo("PUT", "/segments/sources", map[string]any{"order": []string{"theintrodb", "chapters"}})
	wantStatus(t, w, 400)
	wantError(t, w, "provider_not_added")
	if got := decodeBody[[]segmentSourceOut](t, e.adminDo("GET", "/segments/sources", nil)); !reflect.DeepEqual(got, []segmentSourceOut{{"chapters", "Chapters", false, true}, {"audio", "Audio analysis", true, true}}) {
		t.Fatalf("sources after removal = %+v", got)
	}
}

// Audio analysis is listed without Chromaprint, as not available.
func TestSegmentSourcesAudioUnavailable(t *testing.T) {
	e := segmentsEnvAudio(t, &fakeSegments{}, false)
	w := e.adminDo("GET", "/segments/sources", nil)
	wantStatus(t, w, 200)
	want := []segmentSourceOut{{"chapters", "Chapters", true, true}, {"theintrodb", "TheIntroDB", true, true}, {"audio", "Audio analysis", true, false}}
	if got := decodeBody[[]segmentSourceOut](t, w); !reflect.DeepEqual(got, want) {
		t.Fatalf("sources = %+v", got)
	}
	// Switching it on is refused, also with other changes in the request.
	w = e.adminDo("PUT", "/segments/sources", map[string]any{"enabled": map[string]bool{"audio": true, "chapters": false}})
	wantStatus(t, w, 400)
	wantError(t, w, "segment_source_unavailable")
	if got := decodeBody[[]segmentSourceOut](t, e.adminDo("GET", "/segments/sources", nil)); !reflect.DeepEqual(got, want) {
		t.Fatalf("sources after refusal = %+v", got)
	}
	// Switching it off, or ordering it, is fine.
	w = e.adminDo("PUT", "/segments/sources", map[string]any{"order": []string{"audio"}, "enabled": map[string]bool{"audio": false}})
	wantStatus(t, w, 200)
	want = []segmentSourceOut{{"audio", "Audio analysis", false, false}, {"chapters", "Chapters", true, true}, {"theintrodb", "TheIntroDB", true, true}}
	if got := decodeBody[[]segmentSourceOut](t, w); !reflect.DeepEqual(got, want) {
		t.Fatalf("answer = %+v", got)
	}
}

// With Chromaprint, audio analysis can be switched on and ordered.
func TestSegmentSourcesAudioPut(t *testing.T) {
	e := segmentsEnv(t, nil)
	wantStatus(t, e.adminDo("PUT", "/segments/sources", map[string]any{"enabled": map[string]bool{"audio": false}}), 200)
	w := e.adminDo("PUT", "/segments/sources", map[string]any{"order": []string{"audio", "chapters"}, "enabled": map[string]bool{"audio": true}})
	wantStatus(t, w, 200)
	want := []segmentSourceOut{{"audio", "Audio analysis", true, true}, {"chapters", "Chapters", true, true}, {"theintrodb", "TheIntroDB", true, true}}
	if got := decodeBody[[]segmentSourceOut](t, w); !reflect.DeepEqual(got, want) {
		t.Fatalf("answer = %+v", got)
	}
}

func TestSegmentStatus(t *testing.T) {
	f := &fakeSegments{status: segsettings.Status{Enabled: true, Files: 10, WithSegments: 4, Queued: 2, StoppedUntil: 1700000000}}
	e := segmentsEnv(t, f)
	w := e.adminDo("GET", "/segments/status", nil)
	wantStatus(t, w, 200)
	if got := decodeBody[segsettings.Status](t, w); got != f.status {
		t.Fatalf("status = %s", w.Body)
	}
	e = segmentsEnv(t, nil)
	w = e.adminDo("GET", "/segments/status", nil)
	wantStatus(t, w, http.StatusConflict)
	wantError(t, w, "segments_off")
}

func TestSegmentsAuth(t *testing.T) {
	e := segmentsEnv(t, &fakeSegments{})
	e.setupAdmin()
	for _, r := range [][2]string{{"GET", "/segments/sources"}, {"PUT", "/segments/sources"}, {"GET", "/segments/status"}} {
		w := e.do(e.h, r[0], "/admin/api/v1"+r[1], map[string]any{}, withHeader("Content-Type", "application/json"))
		if w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
			t.Fatalf("%v without login: %d", r, w.Code)
		}
	}
}

func TestItemDetailQueuesSegments(t *testing.T) {
	f := &fakeSegments{}
	e := segmentsEnv(t, f)
	_, sesTok, _ := e.tvSession()
	m, file := e.movie("Film", probeH264, "")
	wantStatus(t, e.do(e.h, "GET", "/api/v1/items/"+itoa(m), nil, withBearer(sesTok)), http.StatusOK)
	if got := f.queue(); !reflect.DeepEqual(got, []int64{m}) {
		t.Fatalf("queued = %v", got)
	}
	// Looked up already: not queued again.
	if _, err := e.db.Exec(`INSERT INTO segment_lookups(file_id, source, checked_at, result) VALUES(?, 'theintrodb', 1, 'not_found')`, file); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, e.do(e.h, "GET", "/api/v1/items/"+itoa(m), nil, withBearer(sesTok)), http.StatusOK)
	if got := f.queue(); len(got) != 1 {
		t.Fatalf("queued = %v", got)
	}
	// Without a segment worker the page still works.
	e = segmentsEnv(t, nil)
	_, sesTok, _ = e.tvSession()
	m, _ = e.movie("Film", probeH264, "")
	wantStatus(t, e.do(e.h, "GET", "/api/v1/items/"+itoa(m), nil, withBearer(sesTok)), http.StatusOK)
}

func TestItemDetailQueuesOnlyKindsThatAreOn(t *testing.T) {
	f := &fakeSegments{}
	e := segmentsEnv(t, f)
	_, sesTok, _ := e.tvSession()
	m, _ := e.movie("Film", probeH264, "")
	_, _, ep := e.series("Show")
	e.mustExec(`INSERT INTO settings(key, value) VALUES('segment_movies', 'off')`)
	wantStatus(t, e.do(e.h, "GET", "/api/v1/items/"+itoa(m), nil, withBearer(sesTok)), http.StatusOK)
	if got := f.queue(); len(got) != 0 {
		t.Fatalf("movie queued with movies off: %v", got)
	}
	wantStatus(t, e.do(e.h, "GET", "/api/v1/items/"+itoa(ep), nil, withBearer(sesTok)), http.StatusOK)
	if got := f.queue(); !reflect.DeepEqual(got, []int64{ep}) {
		t.Fatalf("episode queued = %v", got)
	}
	e.mustExec(`INSERT INTO settings(key, value) VALUES('segment_series', 'off')`)
	e.mustExec(`DELETE FROM settings WHERE key = 'segment_movies'`)
	e.mustExec(`DELETE FROM segment_lookups`)
	wantStatus(t, e.do(e.h, "GET", "/api/v1/items/"+itoa(ep), nil, withBearer(sesTok)), http.StatusOK)
	if got := f.queue(); len(got) != 1 {
		t.Fatalf("episode queued with series off: %v", got)
	}
}

type itemSegmentsOut struct {
	Used []struct {
		Kind   string   `json:"kind"`
		StartS float64  `json:"startS"`
		EndS   *float64 `json:"endS"`
		Auto   bool     `json:"auto"`
		Source string   `json:"source"`
	} `json:"used"`
	Sources []struct {
		ID        string          `json:"id"`
		Name      string          `json:"name"`
		Enabled   bool            `json:"enabled"`
		Result    *string         `json:"result"`
		CheckedAt *string         `json:"checkedAt"`
		Segments  []segmentRowOut `json:"segments"`
	} `json:"sources"`
}

type segmentRowOut struct {
	Kind    string   `json:"kind"`
	StartS  float64  `json:"startS"`
	EndS    *float64 `json:"endS"`
	Certain bool     `json:"certain"`
	Used    bool     `json:"used"`
	Fits    bool     `json:"fits"`
}

func TestAdminItemSegmentsMovie(t *testing.T) {
	e := segmentsEnv(t, &fakeSegments{})
	item, file := e.movie("Alpha", probeH264, "")
	res, err := e.db.Exec(`INSERT INTO files(item_id, path, probe_json, problem) VALUES(?, '/media/movies/Alpha-bad.mkv', '', 'unreadable')`, item)
	if err != nil {
		t.Fatal(err)
	}
	bad, _ := res.LastInsertId()
	e.mustExec(`INSERT INTO segments(file_id, source, kind, start_s, end_s, certain) VALUES(?, 'chapters', 'intro', 10, 60, 1)`, file)
	e.mustExec(`INSERT INTO segment_lookups(file_id, source, checked_at, result) VALUES(?, 'theintrodb', 1700000000, 'not_found')`, file)
	w := e.adminDo("GET", "/items/"+itoa(item), nil)
	wantStatus(t, w, http.StatusOK)
	d := decodeBody[struct {
		Files []struct {
			ID       int64            `json:"id"`
			Segments *itemSegmentsOut `json:"segments"`
			Raw      map[string]any   `json:"-"`
		} `json:"files"`
	}](t, w)
	var raw struct {
		Files []map[string]any `json:"files"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &raw)
	for i := range d.Files {
		d.Files[i].Raw = raw.Files[i]
	}
	var got *itemSegmentsOut
	for _, f := range d.Files {
		if f.ID == bad {
			if f.Segments != nil || f.Raw["segments"] != nil {
				t.Fatalf("problem file has segments: %s", w.Body)
			}
		} else if f.ID == file {
			got = f.Segments
		}
	}
	if got == nil || len(got.Used) != 1 || got.Used[0].Kind != "intro" || got.Used[0].StartS != 10 ||
		got.Used[0].EndS == nil || *got.Used[0].EndS != 60 || got.Used[0].Auto || got.Used[0].Source != "chapters" {
		t.Fatalf("segments = %s", w.Body)
	}
	// Audio analysis never looks at movies: it is not listed.
	if len(got.Sources) != 2 {
		t.Fatalf("sources = %+v", got.Sources)
	}
	for i, want := range [][2]string{{"chapters", "Chapters"}, {"theintrodb", "TheIntroDB"}} {
		if got.Sources[i].ID != want[0] || got.Sources[i].Name != want[1] || !got.Sources[i].Enabled {
			t.Fatalf("source %d = %+v", i, got.Sources[i])
		}
	}
	if r := got.Sources[0]; len(r.Segments) != 1 || !r.Segments[0].Used || !r.Segments[0].Certain {
		t.Fatalf("chapters = %+v", r)
	}
	if r := got.Sources[1]; r.Result == nil || *r.Result != "not_found" || r.CheckedAt == nil || len(r.Segments) != 0 {
		t.Fatalf("theintrodb = %+v", r)
	}
	if !bytes.Contains(w.Body.Bytes(), []byte(`"result":null,"checkedAt":null,"segments":[{`)) || !bytes.Contains(w.Body.Bytes(), []byte(`"segments":[]`)) {
		t.Fatalf("nulls missing: %s", w.Body)
	}
}

func TestAdminItemSegmentsEpisodes(t *testing.T) {
	e := segmentsEnv(t, &fakeSegments{})
	series, season, ep1 := e.series("Show")
	_, f1 := e.addEpisode(season, 1, 2, "Two", probeH264, "")
	_ = ep1
	var withRows int64
	e.db.QueryRow(`SELECT id FROM files WHERE item_id = ?`, ep1).Scan(&withRows)
	e.mustExec(`INSERT INTO segments(file_id, source, kind, start_s, end_s, certain) VALUES(?, 'chapters', 'intro', 5, 50, 1)`, withRows)
	w := e.adminDo("GET", "/items/"+itoa(series), nil)
	wantStatus(t, w, http.StatusOK)
	d := decodeBody[struct {
		Seasons []struct {
			Episodes []struct {
				Files []struct {
					ID       int64            `json:"id"`
					Playable bool             `json:"playable"`
					Segments *itemSegmentsOut `json:"segments"`
				} `json:"files"`
			} `json:"episodes"`
		} `json:"seasons"`
	}](t, w)
	n := 0
	for _, s := range d.Seasons {
		for _, ep := range s.Episodes {
			for _, f := range ep.Files {
				if !f.Playable {
					continue
				}
				n++
				if f.Segments == nil || len(f.Segments.Sources) != 3 || f.Segments.Sources[2].ID != "audio" || f.Segments.Used == nil {
					t.Fatalf("file %d segments = %+v in %s", f.ID, f.Segments, w.Body)
				}
				if f.ID == withRows && len(f.Segments.Used) != 1 || f.ID == f1 && len(f.Segments.Used) != 0 {
					t.Fatalf("file %d used = %+v", f.ID, f.Segments.Used)
				}
			}
		}
	}
	if n != 2 {
		t.Fatalf("playable files = %d", n)
	}
}

// sourceIDs are the ids of the sources of each playable file, per episode title.
func episodeSourceIDs(t *testing.T, body []byte) map[string][]string {
	t.Helper()
	var d struct {
		Seasons []struct {
			Episodes []struct {
				Title string `json:"title"`
				Files []struct {
					Segments *itemSegmentsOut `json:"segments"`
				} `json:"files"`
			} `json:"episodes"`
		} `json:"seasons"`
	}
	if err := json.Unmarshal(body, &d); err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, s := range d.Seasons {
		for _, ep := range s.Episodes {
			for _, f := range ep.Files {
				if f.Segments == nil {
					continue
				}
				ids := []string{}
				for _, src := range f.Segments.Sources {
					ids = append(ids, src.ID)
				}
				out[ep.Title] = ids
			}
		}
	}
	return out
}

// Audio analysis only checks episodes of a season above 0, so a special
// does not list it; and without Chromaprint nothing lists it.
func TestAdminItemSegmentsAudioListed(t *testing.T) {
	e := segmentsEnv(t, &fakeSegments{})
	series, _, _ := e.series("Show")
	res, err := e.db.Exec(`INSERT INTO items(kind, parent_id, library_id, title, sort_title, season, added_at)
		VALUES('season', ?, ?, 'Specials', 'specials', 0, 1)`, series, e.lib)
	if err != nil {
		t.Fatal(err)
	}
	specials, _ := res.LastInsertId()
	e.addEpisode(specials, 0, 1, "Special", probeH264, "")
	w := e.adminDo("GET", "/items/"+itoa(series), nil)
	wantStatus(t, w, http.StatusOK)
	got := episodeSourceIDs(t, w.Body.Bytes())
	if want := []string{"chapters", "theintrodb", "audio"}; !reflect.DeepEqual(got["Episode 1"], want) {
		t.Fatalf("season 1 episode sources = %v", got["Episode 1"])
	}
	if want := []string{"chapters", "theintrodb"}; !reflect.DeepEqual(got["Special"], want) {
		t.Fatalf("special sources = %v", got["Special"])
	}

	e = segmentsEnvAudio(t, &fakeSegments{}, false)
	series, _, _ = e.series("Show")
	w = e.adminDo("GET", "/items/"+itoa(series), nil)
	wantStatus(t, w, http.StatusOK)
	if want := []string{"chapters", "theintrodb"}; !reflect.DeepEqual(episodeSourceIDs(t, w.Body.Bytes())["Episode 1"], want) {
		t.Fatalf("without Chromaprint: %s", w.Body)
	}
}
