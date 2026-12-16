// Package picworker finds the text burned into the bottom of the picture
// (picturetext.Analyse) of the played file of every movie and episode with
// a text subtitle in a wanted language, in the background, and stores the
// ranges in picture_text. Subtitles over those ranges move to the top.
package picworker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yomiwatch/yomi-server/internal/hw"
	"github.com/yomiwatch/yomi-server/internal/picturetext"
	"github.com/yomiwatch/yomi-server/internal/play"
	"github.com/yomiwatch/yomi-server/internal/probe"
	"github.com/yomiwatch/yomi-server/internal/proccost"
	"github.com/yomiwatch/yomi-server/internal/subsettings"
)

const (
	// tick is how often the worker looks for files due for analysis.
	tick = time.Minute
	// budget is how long one wake may analyse; checked before each file,
	// the next wake goes on.
	budget = 5 * time.Minute
	// watchingFor: progress stored this recently means someone is
	// watching, and the analysis waits (as segworker's audio analysis).
	watchingFor = 60 * time.Second
	// retryError: a failed analysis is tried again after this.
	retryError = 24 * time.Hour
	// watchEvery: how often a running analysis checks whether someone
	// started watching or the setting was switched off.
	watchEvery = 10 * time.Second
	// minFileLimit: the least time one file may take (see fileLimit).
	minFileLimit = 30 * time.Minute
)

// fileLimit is how long the analysis of a file of durationS may take
// before it counts as failed (an ffmpeg stalled on a hung mount would
// block the worker for ever): twice the duration, as a slow disk or CPU
// at the lowest priority can decode at about real time; at least
// minFileLimit, for short files and an unknown duration.
func fileLimit(durationS float64) time.Duration {
	return max(minFileLimit, time.Duration(2*durationS*float64(time.Second)))
}

// Results (picture_text.result).
const (
	resultOK    = "ok"
	resultError = "error"
)

// Config holds the worker's dependencies.
type Config struct {
	DB     *sql.DB // writer
	ReadDB *sql.DB // nil: DB
	FFmpeg string
	// Analyse finds the text ranges of a file, decoding on the GPU at
	// device ("" = software); nil: picturetext.AnalyseOn with FFmpeg and the
	// default parameters.
	Analyse func(ctx context.Context, path string, durationS float64, device string) ([]picturetext.Range, error)
	// Hardware is the current hardware test result; nil: software only.
	Hardware func() hw.Hardware
	// MetadataLanguage gives the default subtitle language; nil: none.
	MetadataLanguage func(ctx context.Context) string
	Logger           *slog.Logger
	Now              func() time.Time
}

// Worker analyses files, one wake at a time.
type Worker struct {
	cfg        Config
	db, rd     *sql.DB
	log        *slog.Logger
	now        func() time.Time
	watchEvery time.Duration
	fileLimit  func(durationS float64) time.Duration
}

// New creates a worker; Run starts it.
func New(cfg Config) *Worker {
	if cfg.ReadDB == nil {
		cfg.ReadDB = cfg.DB
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Analyse == nil {
		ffmpeg := cfg.FFmpeg
		cfg.Analyse = func(ctx context.Context, path string, durationS float64, device string) ([]picturetext.Range, error) {
			return picturetext.AnalyseOn(ctx, ffmpeg, path, durationS, picturetext.DefaultParams, device)
		}
	}
	return &Worker{cfg: cfg, db: cfg.DB, rd: cfg.ReadDB, log: cfg.Logger, now: cfg.Now, watchEvery: watchEvery,
		fileLimit: fileLimit}
}

// Run looks for due files every tick until ctx ends.
func (w *Worker) Run(ctx context.Context) {
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		w.round(ctx)
	}
}

func (w *Worker) getter(ctx context.Context) subsettings.Getter {
	return subsettings.DBGetter(ctx, w.rd)
}

func (w *Worker) on(ctx context.Context) bool { return subsettings.PictureText(w.getter(ctx)) }

// languages are the wanted subtitle languages.
func (w *Worker) languages(ctx context.Context) []string {
	ml := ""
	if w.cfg.MetadataLanguage != nil {
		ml = w.cfg.MetadataLanguage(ctx)
	}
	return subsettings.Languages(w.getter(ctx), ml)
}

// round analyses due files, newest added first, until none is due, the
// budget is spent, someone watches or the setting is off.
func (w *Worker) round(ctx context.Context) {
	langs := w.languages(ctx)
	if len(langs) == 0 {
		return
	}
	start := w.now()
	done := map[int64]bool{}
	analysed, withText := 0, 0
	ctx, meter := proccost.Start(ctx)
	defer func() { // also an analysis that was stopped cost something
		if analysed > 0 || meter.Total() != (proccost.Cost{}) {
			w.log.Info("picture text analysed", append([]any{"files", analysed, "withText", withText},
				meter.Total().Attrs()...)...)
		}
	}()
	for {
		if ctx.Err() != nil || w.now().Sub(start) >= budget || !w.on(ctx) || w.watching(ctx) {
			return
		}
		t, ok, err := w.next(ctx, langs)
		if err != nil {
			if ctx.Err() == nil {
				w.log.Warn("reading files for picture text failed", "err", err)
			}
			return
		}
		if !ok || done[t.fileID] {
			return // none due, or still due after its analysis (storing failed): next wake
		}
		done[t.fileID] = true
		ranges, ok := w.analyse(ctx, t)
		if !ok {
			return
		}
		analysed++
		if len(ranges) > 0 {
			withText++
		}
	}
}

// target is a file due for analysis.
type target struct {
	fileID      int64
	path        string
	size, mtime int64
	probeJSON   string
}

// analyse analyses t and stores the result; ok false when it was stopped
// (ctx ended, someone started watching, the setting went off) or storing
// failed, and the wake stops.
func (w *Worker) analyse(ctx context.Context, t target) (ranges []picturetext.Range, ok bool) {
	var dur float64
	device := ""
	if info, err := probe.Parse([]byte(t.probeJSON)); err == nil {
		dur = info.DurationS
		if w.cfg.Hardware != nil {
			if h := w.cfg.Hardware(); h.Kind == "vaapi" && h.Decodes(play.VideoKey(info.Video)) {
				device = h.Device
			}
		}
	}
	limit := w.fileLimit(dur)
	actx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var stopped atomic.Bool
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		tk := time.NewTicker(w.watchEvery)
		defer tk.Stop()
		for {
			select {
			case <-done:
				return
			case <-tk.C:
				if ctx.Err() == nil && (!w.on(ctx) || w.watching(ctx)) {
					stopped.Store(true)
					cancel()
					return
				}
			}
		}
	}()
	mctx, meter := proccost.Start(actx)
	ranges, err := w.cfg.Analyse(mctx, t.path, dur, device)
	close(done)
	wg.Wait()
	c := meter.Total()
	w.log.Log(ctx, c.Level(), "picture text of a file analysed", append([]any{"file", t.fileID, "path", t.path}, c.Attrs()...)...)
	if ctx.Err() != nil || stopped.Load() {
		return nil, false
	}
	result := resultOK
	if errors.Is(actx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("took longer than %s", limit)
	}
	if err != nil {
		w.log.Warn("finding text in the picture failed", "file", t.fileID, "err", err)
		result, ranges = resultError, nil
	}
	off := videoStartMs(t.probeJSON)
	pairs := make([][2]int64, 0, len(ranges))
	for _, r := range ranges {
		pairs = append(pairs, [2]int64{r.FromMs + off, r.ToMs + off})
	}
	js, _ := json.Marshal(pairs)
	if _, err := w.db.ExecContext(ctx, `INSERT INTO picture_text(file_id, size, mtime, checked_at, result, ranges)
		VALUES(?, ?, ?, ?, ?, ?)
		ON CONFLICT(file_id) DO UPDATE SET size = excluded.size, mtime = excluded.mtime,
			checked_at = excluded.checked_at, result = excluded.result, ranges = excluded.ranges`,
		t.fileID, t.size, t.mtime, w.now().Unix(), result, string(js)); err != nil {
		if ctx.Err() == nil {
			w.log.Warn("storing picture text failed", "file", t.fileID, "err", err)
		}
		return nil, false
	}
	return ranges, true
}

// videoStartMs is how far after the start of the file the video starts
// (its stream's start_time after the format's), in milliseconds, read from
// stored ffprobe JSON; 0 when not known. ffmpeg's first frame is there, so
// the analysis's frame times count from it.
func videoStartMs(probeJSON string) int64 {
	var raw struct {
		Format struct {
			StartTime string `json:"start_time"`
		} `json:"format"`
		Streams []struct {
			CodecType   string         `json:"codec_type"`
			StartTime   string         `json:"start_time"`
			Disposition map[string]int `json:"disposition"`
		} `json:"streams"`
	}
	if json.Unmarshal([]byte(probeJSON), &raw) != nil {
		return 0
	}
	for _, s := range raw.Streams {
		if s.CodecType != "video" || s.Disposition["attached_pic"] != 0 {
			continue
		}
		v, err := strconv.ParseFloat(s.StartTime, 64)
		if err != nil {
			return 0
		}
		f, _ := strconv.ParseFloat(raw.Format.StartTime, 64)
		return max(0, int64(math.Round((v-f)*1000)))
	}
	return 0
}

// playedFile is the id of the played file of item i (what
// catalog.PickPlayable picks: a good file with the widest video, else the
// first one with a problem; as segworker).
const playedFile = `(SELECT f.id FROM files f WHERE f.item_id = i.id
	ORDER BY f.problem != '', COALESCE(f.video_width, 0) DESC, f.id LIMIT 1)`

// qualifies: the played file pf of a movie or episode i, with a text
// subtitle in a wanted language (@langs, a JSON list): an embedded track,
// or a subtitle file that is not out of sync or rejected.
const qualifies = `FROM items i JOIN files pf ON pf.id = ` + playedFile + `
	WHERE i.kind IN ('movie', 'episode') AND pf.problem = '' AND EXISTS (
		SELECT 1 FROM json_each(@langs) l WHERE pf.sub_langs LIKE '%,' || l.value || ',%'
			OR EXISTS (SELECT 1 FROM subtitles s WHERE s.file_id = pf.id AND s.language = l.value
				AND s.status NOT IN ('out_of_sync', 'rejected')))`

// next gives the newest added file due for analysis: none stored, the
// file changed since, or an error older than retryError.
func (w *Worker) next(ctx context.Context, langs []string) (t target, ok bool, err error) {
	l, _ := json.Marshal(langs)
	err = w.rd.QueryRowContext(ctx, `SELECT pf.id, pf.path, pf.size, pf.mtime, pf.probe_json `+qualifies+`
		AND NOT EXISTS (SELECT 1 FROM picture_text p WHERE p.file_id = pf.id AND p.size = pf.size AND p.mtime = pf.mtime
			AND (p.result = 'ok' OR p.checked_at > @error))
		ORDER BY i.added_at DESC, i.id DESC LIMIT 1`,
		sql.Named("langs", string(l)), sql.Named("error", w.now().Add(-retryError).Unix())).
		Scan(&t.fileID, &t.path, &t.size, &t.mtime, &t.probeJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return t, false, nil
	}
	return t, err == nil, err
}

// watching reports whether someone is watching: progress stored in the
// last watchingFor.
func (w *Worker) watching(ctx context.Context) bool {
	var yes bool
	err := w.rd.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM progress WHERE updated_at >= ?)`,
		w.now().Add(-watchingFor).Unix()).Scan(&yes)
	if err != nil {
		if ctx.Err() == nil {
			w.log.Warn("reading progress failed", "err", err)
		}
		return true // not known: wait
	}
	return yes
}

// Status counts the files that qualify for analysis (total) and those of
// them that were looked at since they last changed (checked): a file that
// could not be read counts too, so the progress can reach the total.
func (w *Worker) Status(ctx context.Context) (checked, total int, err error) {
	l, _ := json.Marshal(w.languages(ctx))
	err = w.rd.QueryRowContext(ctx, `SELECT COALESCE(SUM(EXISTS (SELECT 1 FROM picture_text p WHERE p.file_id = pf.id
			AND p.size = pf.size AND p.mtime = pf.mtime)), 0), COUNT(*) `+qualifies,
		sql.Named("langs", string(l))).Scan(&checked, &total)
	return checked, total, err
}

// Ranges are the stored text ranges of a file; ok false when none are
// stored, the analysis failed or the file changed since.
func Ranges(ctx context.Context, db *sql.DB, fileID int64) ([]picturetext.Range, bool, error) {
	var result, js string
	err := db.QueryRowContext(ctx, `SELECT p.result, p.ranges FROM picture_text p JOIN files f ON f.id = p.file_id
		WHERE p.file_id = ? AND p.size = f.size AND p.mtime = f.mtime`, fileID).Scan(&result, &js)
	if errors.Is(err, sql.ErrNoRows) || err == nil && result != resultOK {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var pairs [][2]int64
	if err := json.Unmarshal([]byte(js), &pairs); err != nil {
		return nil, false, err
	}
	out := make([]picturetext.Range, 0, len(pairs))
	for _, p := range pairs {
		out = append(out, picturetext.Range{FromMs: p[0], ToMs: p[1]})
	}
	return out, true, nil
}
