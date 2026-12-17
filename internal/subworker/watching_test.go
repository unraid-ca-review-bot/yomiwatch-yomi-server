package subworker

import (
	"context"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yomiwatch/yomi-server/internal/opensubtitles"
	"github.com/yomiwatch/yomi-server/internal/probe"
	"github.com/yomiwatch/yomi-server/internal/subsync"
)

// The speech in the audio decodes a whole audio track: it waits while
// someone watches, and the subtitle is checked in a later run. Nothing is
// marked as failed.

// watchAt stores progress of item updated at: someone watched then.
func (e *env) watchAt(item int64, at time.Time) {
	e.t.Helper()
	r := e.exec(`INSERT INTO profiles(name) VALUES(?)`, "P"+strconv.FormatInt(at.UnixNano(), 10))
	profile, _ := r.LastInsertId()
	e.exec(`INSERT INTO progress(profile_id, item_id, position_s, updated_at) VALUES(?, ?, 100, ?)`,
		profile, item, at.Unix())
}

// notFailed fails the test when the job of f in nl was marked failed.
func (e *env) notFailed(f int64) {
	e.t.Helper()
	if j := e.job(f, "nl"); j != nil && (j.result == "audio_failed" || j.result == "reference_failed") {
		e.t.Fatalf("marked failed: %+v", j)
	}
}

func TestAudioCheckWaitsWhileWatching(t *testing.T) {
	e := newEnv(t)
	e.useSpeech()
	item, f, p := e.movie("Dune", 1, probeNoRef, 1)
	e.sidecar(f, filepath.Join(filepath.Dir(p), "Dune.nl.srt"), "nl", false, srt("SYNC", 30))
	e.watchAt(item, e.now.Add(-10*time.Second))
	e.run()
	if e.speeches != 0 {
		t.Fatalf("speech detected while watching: %d", e.speeches)
	}
	if s := one(t, e.subsOf(f), "sidecar"); s.Status != "unchecked" || s.CheckedMtime != 0 {
		t.Fatalf("while watching: %+v", s)
	}
	e.notFailed(f)
	e.now = e.now.Add(2 * time.Minute)
	e.run()
	if s := one(t, e.subsOf(f), "sidecar"); s.Status != "in_sync" || e.speeches != 1 {
		t.Errorf("after watching: %+v, speeches %d", s, e.speeches)
	}
}

func TestWatchingStopsSpeech(t *testing.T) {
	e := newEnv(t)
	item, f, p := e.movie("Dune", 1, probeNoRef, 1)
	e.sidecar(f, filepath.Join(filepath.Dir(p), "Dune.nl.srt"), "nl", false, srt("SYNC", 30))
	e.w.watchEvery = 10 * time.Millisecond
	cancelled := false
	e.w.cfg.Speech = func(ctx context.Context, fileID int64, path string, info probe.Info) ([]subsync.Interval, error) {
		e.speeches++
		if e.speeches == 1 {
			e.watchAt(item, e.now)
			select {
			case <-ctx.Done():
				cancelled = true
				return nil, ctx.Err()
			case <-time.After(5 * time.Second):
			}
		}
		return []subsync.Interval{{Start: time.Second, End: 600 * time.Second}}, nil
	}
	e.run()
	if !cancelled {
		t.Fatal("the speech detection was not stopped")
	}
	if s := one(t, e.subsOf(f), "sidecar"); s.Status != "unchecked" || s.CheckedMtime != 0 {
		t.Fatalf("after the stop: %+v", s)
	}
	e.notFailed(f)
	e.now = e.now.Add(2 * time.Minute)
	e.run()
	if s := one(t, e.subsOf(f), "sidecar"); s.Status != "in_sync" || e.speeches != 2 {
		t.Errorf("after watching: %+v, speeches %d", s, e.speeches)
	}
}

// A reference waiting for its check against the audio is not used
// unchecked meanwhile.
func TestReferenceToAudioWaitsWhileWatching(t *testing.T) {
	e := newEnv(t)
	e.useSpeech()
	e.refTrack("SHIFT")
	item, f, p := e.movie("Dune", 1, probeRef, 1)
	e.sidecar(f, filepath.Join(filepath.Dir(p), "Dune.nl.srt"), "nl", false, srt("SYNC", 30))
	e.watchAt(item, e.now.Add(-10*time.Second))
	e.run()
	if e.speeches != 0 || e.syncer.calls != 0 {
		t.Fatalf("while watching: speeches %d syncs %d", e.speeches, e.syncer.calls)
	}
	if s := one(t, e.subsOf(f), "sidecar"); s.Status != "unchecked" || s.CheckedMtime != 0 {
		t.Fatalf("while watching: %+v", s)
	}
	e.notFailed(f)
	e.now = e.now.Add(2 * time.Minute)
	e.run()
	if !reflect.DeepEqual(e.syncer.refStarts, []time.Duration{time.Second}) {
		t.Errorf("reference starts %v, want the corrected 1s", e.syncer.refStarts)
	}
	if s := one(t, e.subsOf(f), "sidecar"); s.Status != "in_sync" {
		t.Errorf("after watching: %+v", s)
	}
}

// A download is kept unchecked while someone watches, and checked later
// without downloading it again.
func TestDownloadCheckWaitsWhileWatching(t *testing.T) {
	for name, tc := range map[string]struct {
		probe, file string
	}{
		"no reference":       {probeNoRef, "SHIFT"},
		"reference to audio": {probeRef, "SYNC"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.useSpeech()
			e.refTrack("SHIFT")
			item, f, _ := e.movie("Dune", 1, tc.probe, 1)
			e.client.byHash["h:Dune.mkv"] = []opensubtitles.Candidate{cand(12, "nl")}
			e.client.files[12] = srt(tc.file, 30)
			e.watchAt(item, e.now.Add(-10*time.Second))
			e.run()
			if e.speeches != 0 || e.syncer.calls != 0 || e.syncer.audioCalls != 0 {
				t.Fatalf("while watching: speeches %d syncs %d audio syncs %d", e.speeches, e.syncer.calls, e.syncer.audioCalls)
			}
			if d := one(t, e.subsOf(f), "download"); d.Status != "unchecked" || d.CheckedMtime != 0 {
				t.Fatalf("while watching: %+v", d)
			}
			if j := e.job(f, "nl"); j == nil || j.result != "found" {
				t.Fatalf("job %+v", j)
			}
			e.now = e.now.Add(2 * time.Minute)
			e.run()
			d := one(t, e.subsOf(f), "download")
			if d.Status != "in_sync" || d.CheckedMtime == 0 {
				t.Errorf("after watching: %+v", d)
			}
			if tc.probe == probeNoRef && !strings.Contains(d.Correction, `"method":"audio"`) {
				t.Errorf("correction %s", d.Correction)
			}
			if n := len(e.client.downloaded()); n != 1 {
				t.Errorf("downloaded %d times", n)
			}
		})
	}
}

// What the admin asks for runs right away, also while someone watches:
// Sync subtitles (SyncNow) and Search subtitles (SearchNow).
func TestAskedRunsWhileWatching(t *testing.T) {
	t.Run("sync", func(t *testing.T) {
		e := newEnv(t)
		e.useSpeech()
		item, f, p := e.movie("Dune", 1, probeNoRef, 1)
		e.sidecar(f, filepath.Join(filepath.Dir(p), "Dune.nl.srt"), "nl", false, srt("SYNC", 30))
		e.watchAt(item, e.now.Add(-10*time.Second))
		if err := e.w.SyncNow(e.ctx, item); err != nil {
			t.Fatal(err)
		}
		e.w.drain(e.ctx)
		if s := one(t, e.subsOf(f), "sidecar"); s.Status != "in_sync" || e.speeches != 1 {
			t.Errorf("sidecar %+v, speeches %d", s, e.speeches)
		}
	})
	t.Run("search", func(t *testing.T) {
		e := newEnv(t)
		e.useSpeech()
		item, f, _ := e.movie("Dune", 1, probeNoRef, 1)
		e.client.byHash["h:Dune.mkv"] = []opensubtitles.Candidate{cand(12, "nl")}
		e.client.files[12] = srt("SHIFT", 30)
		e.watchAt(item, e.now.Add(-10*time.Second))
		if err := e.w.SearchNow(e.ctx, item); err != nil {
			t.Fatal(err)
		}
		e.w.drain(e.ctx)
		if d := one(t, e.subsOf(f), "download"); d.Status != "in_sync" || e.speeches != 1 {
			t.Errorf("download %+v, speeches %d", d, e.speeches)
		}
	})
}

// A new title queued by the scan is automatic work: it waits.
func TestQueuedNewWaitsWhileWatching(t *testing.T) {
	e := newEnv(t)
	e.useSpeech()
	item, f, _ := e.movie("Dune", 1, probeNoRef, e.now.Unix()+1)
	e.client.byHash["h:Dune.mkv"] = []opensubtitles.Candidate{cand(12, "nl")}
	e.client.files[12] = srt("SHIFT", 30)
	e.watchAt(item, e.now.Add(-10*time.Second))
	e.w.QueueNew(e.ctx)
	e.w.drain(e.ctx)
	if e.speeches != 0 {
		t.Fatalf("speech detected while watching: %d", e.speeches)
	}
	if d := one(t, e.subsOf(f), "download"); d.Status != "unchecked" || d.CheckedMtime != 0 {
		t.Errorf("download %+v", d)
	}
}

// Speech kept from an earlier detection decodes nothing: the check does
// not wait while someone watches.
func TestCachedSpeechDoesNotWait(t *testing.T) {
	e := newEnv(t)
	e.useSpeech()
	item, f, p := e.movie("Dune", 1, probeNoRef, 1)
	e.sidecar(f, filepath.Join(filepath.Dir(p), "Dune.nl.srt"), "nl", false, srt("SYNC", 30))
	e.w.cfg.CachedSpeech = func(fileID int64, path string, info probe.Info) ([]subsync.Interval, bool) {
		return []subsync.Interval{{Start: time.Second, End: 600 * time.Second}}, true
	}
	e.watchAt(item, e.now.Add(-10*time.Second))
	e.run()
	if s := one(t, e.subsOf(f), "sidecar"); s.Status != "in_sync" || e.speeches != 0 {
		t.Errorf("sidecar %+v, speeches %d", s, e.speeches)
	}
}

// What waited is picked up once nobody watches, not at the next run time.
func TestRunAfterWatching(t *testing.T) {
	e := newEnv(t)
	e.useSpeech()
	item, f, p := e.movie("Dune", 1, probeNoRef, 1)
	e.sidecar(f, filepath.Join(filepath.Dir(p), "Dune.nl.srt"), "nl", false, srt("SYNC", 30))
	pending := func() bool {
		e.w.mu.Lock()
		defer e.w.mu.Unlock()
		return e.w.pendingAll
	}
	e.w.afterWatching(e.ctx)
	if pending() {
		t.Fatal("a run queued without anything waiting")
	}
	e.watchAt(item, e.now.Add(-10*time.Second))
	e.run()
	e.w.afterWatching(e.ctx)
	if pending() {
		t.Fatal("a run queued while someone still watches")
	}
	e.now = e.now.Add(2 * time.Minute)
	e.w.afterWatching(e.ctx)
	if !pending() {
		t.Fatal("no run queued once nobody watches")
	}
	e.w.drain(e.ctx)
	if s := one(t, e.subsOf(f), "sidecar"); s.Status != "in_sync" || e.speeches != 1 {
		t.Errorf("after watching: %+v, speeches %d", s, e.speeches)
	}
	e.w.afterWatching(e.ctx)
	if pending() {
		t.Error("queued again after the run went on")
	}
}
