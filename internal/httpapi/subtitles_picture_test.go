package httpapi

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

// pictureTextVTT: one cue over text in the picture (23:38–23:40), one not.
const pictureTextVTT = "WEBVTT\n\n00:23:38.000 --> 00:23:40.000\nOver text\n\n00:00:01.000 --> 00:00:02.000\nClear\n"

// pictureTextEnv: a movie with an embedded text track whose conversion
// gives pictureTextVTT, and stored picture text at 23:38.5–23:40.
func pictureTextEnv(t *testing.T) (e *env, fileID int64, url string) {
	e = newEnv(t)
	_, sesTok, _ := e.tvSession()
	item, fileID := e.movie("Alpha", probeH264, "")
	if _, err := e.db.Exec(`UPDATE files SET size = 100, mtime = 5 WHERE id = ?`, fileID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`INSERT INTO picture_text(file_id, size, mtime, checked_at, result, ranges)
		VALUES(?, 100, 5, 1, 'ok', '[[1418500,1420000]]')`, fileID); err != nil {
		t.Fatal(err)
	}
	e.subMu.Lock()
	e.subHook = func(ctx context.Context, path string, index int, w io.Writer) error {
		_, err := io.WriteString(w, pictureTextVTT)
		return err
	}
	e.subMu.Unlock()
	return e, fileID, e.play(sesTok, item, 0).subURL(2)
}

func TestSubtitleTopWhenPictureText(t *testing.T) {
	e, _, url := pictureTextEnv(t)
	w := e.do(e.h, "GET", url, nil)
	wantStatus(t, w, 200)
	want := strings.Replace(pictureTextVTT, "00:23:40.000\n", "00:23:40.000 line:0\n", 1)
	if w.Body.String() != want {
		t.Fatalf("body = %q", w.Body)
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/vtt; charset=utf-8" {
		t.Fatalf("content type %q", ct)
	}
	// The changed body has no validator it shares with the unchanged one:
	// a copy cached before (or after) the switch changed is never
	// confirmed as current.
	if cc := w.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("Cache-Control = %q", cc)
	}
	if lm := w.Header().Get("Last-Modified"); lm != "" {
		t.Fatalf("Last-Modified = %q", lm)
	}
	w = e.do(e.h, "GET", url, nil, func(r *http.Request) {
		r.Header.Set("If-Modified-Since", "Mon, 01 Jan 2224 00:00:00 GMT")
	})
	wantStatus(t, w, 200)
	if !strings.Contains(w.Body.String(), "line:0") {
		t.Fatalf("body = %q", w.Body)
	}
}

func TestSubtitleUnchangedWhenOff(t *testing.T) {
	e, _, url := pictureTextEnv(t)
	if _, err := e.db.Exec(`INSERT INTO settings(key, value) VALUES('subtitle_picture_text', 'off')`); err != nil {
		t.Fatal(err)
	}
	w := e.do(e.h, "GET", url, nil)
	wantStatus(t, w, 200)
	if w.Body.String() != pictureTextVTT {
		t.Fatalf("body = %q", w.Body)
	}
	if w.Header().Get("Last-Modified") == "" {
		t.Fatal("unchanged body lost its Last-Modified")
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("Cache-Control = %q", cc)
	}
}

func TestStaleRangesNotUsed(t *testing.T) {
	e, fileID, url := pictureTextEnv(t)
	if _, err := e.db.Exec(`UPDATE files SET size = 200 WHERE id = ?`, fileID); err != nil {
		t.Fatal(err)
	}
	w := e.do(e.h, "GET", url, nil)
	wantStatus(t, w, 200)
	if w.Body.String() != pictureTextVTT {
		t.Fatalf("body = %q", w.Body)
	}
}

func TestBrokenPictureTextServedUnchanged(t *testing.T) {
	e, fileID, url := pictureTextEnv(t)
	if _, err := e.db.Exec(`UPDATE picture_text SET ranges = 'not json' WHERE file_id = ?`, fileID); err != nil {
		t.Fatal(err)
	}
	w := e.do(e.h, "GET", url, nil)
	wantStatus(t, w, 200)
	if w.Body.String() != pictureTextVTT {
		t.Fatalf("body = %q", w.Body)
	}
}
