// Package segments stores and merges the parts of a file a viewer can skip
// (intro, recap, credits, preview), per source.
package segments

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"
	"time"
)

type Kind string

const (
	KindIntro   Kind = "intro"
	KindRecap   Kind = "recap"
	KindCredits Kind = "credits"
	KindPreview Kind = "preview"
)

const (
	SourceChapters   = "chapters"
	SourceAudio      = "audio"
	SourceTheIntroDB = "theintrodb"
)

// KeySources is the settings key holding the sources as JSON [{"id","enabled"}].
const KeySources = "segment_sources"

// Segment is one stretch of a file. EndS nil means the end of the file.
type Segment struct {
	Kind    Kind
	StartS  float64
	EndS    *float64
	Certain bool
	Source  string
}

// Public is the JSON clients get; Auto means skipping may happen without asking.
type Public struct {
	Kind   Kind     `json:"kind"`
	StartS float64  `json:"startS"`
	EndS   *float64 `json:"endS"`
	Auto   bool     `json:"auto"`
}

type Source struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
}

// Sources gives the sources in priority order: the stored order (ids that
// are neither chapters, audio nor an added provider dropped), then
// chapters, added providers and audio that are not stored yet, enabled.
// Chapters comes first when nothing is stored, audio last.
func Sources(get func(string) (string, bool), added []string) []Source {
	known := map[string]bool{SourceChapters: true, SourceAudio: true}
	for _, a := range added {
		known[a] = true
	}
	var stored []Source
	if raw, ok := get(KeySources); ok {
		_ = json.Unmarshal([]byte(raw), &stored)
	}
	out := []Source{}
	seen := map[string]bool{}
	for _, s := range stored {
		if known[s.ID] && !seen[s.ID] {
			seen[s.ID] = true
			out = append(out, s)
		}
	}
	builtIn := append(append([]string{SourceChapters}, added...), SourceAudio)
	for _, id := range builtIn {
		if !seen[id] {
			seen[id] = true
			out = append(out, Source{ID: id, Enabled: true})
		}
	}
	return out
}

// Replace swaps the segments one source has for a file and records the
// lookup, in one transaction.
func Replace(ctx context.Context, db *sql.DB, fileID int64, source string, segs []Segment, result string, now time.Time) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM segments WHERE file_id=? AND source=?`, fileID, source); err != nil {
		return err
	}
	for _, s := range segs {
		var end any
		if s.EndS != nil {
			end = *s.EndS
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO segments(file_id,source,kind,start_s,end_s,certain) VALUES(?,?,?,?,?,?)`,
			fileID, source, string(s.Kind), s.StartS, end, s.Certain); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO segment_lookups(file_id,source,checked_at,result) VALUES(?,?,?,?)
		ON CONFLICT(file_id,source) DO UPDATE SET checked_at=excluded.checked_at, result=excluded.result`,
		fileID, source, now.Unix(), result); err != nil {
		return err
	}
	return tx.Commit()
}

// Execer runs a statement: a *sql.DB or a *sql.Tx.
type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Forget drops the segments and lookups of files whose video or match
// changed (replaced at the same path, moved to another item), so every
// source looks them up again.
func Forget(ctx context.Context, ex Execer, fileIDs ...int64) error {
	for _, id := range fileIDs {
		for _, q := range []string{`DELETE FROM segments WHERE file_id = ?`, `DELETE FROM segment_lookups WHERE file_id = ?`} {
			if _, err := ex.ExecContext(ctx, q, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// ForgetItem is Forget for the files of an item whose match or number
// changed, and of its seasons and episodes (a series).
func ForgetItem(ctx context.Context, ex Execer, itemID int64) error {
	const files = `SELECT f.id FROM files f JOIN items i ON i.id = f.item_id
		WHERE i.id = ?1 OR i.parent_id = ?1 OR i.parent_id IN (SELECT id FROM items WHERE parent_id = ?1)`
	for _, table := range []string{"segments", "segment_lookups"} {
		if _, err := ex.ExecContext(ctx, `DELETE FROM `+table+` WHERE file_id IN (`+files+`)`, itemID); err != nil {
			return err
		}
	}
	return nil
}

// Sane reports whether a segment is plausible for a file of durationS
// seconds (0 = unknown, then only the order of start and end is checked).
func Sane(s Segment, durationS float64) bool {
	if s.StartS < 0 || (s.EndS != nil && *s.EndS <= s.StartS) {
		return false
	}
	if durationS <= 0 {
		return true
	}
	if s.StartS >= durationS || (s.EndS != nil && *s.EndS > durationS) {
		return false
	}
	half := durationS / 2
	switch s.Kind {
	case KindIntro, KindRecap:
		return s.EndS != nil && *s.EndS <= half
	case KindCredits, KindPreview:
		return s.StartS >= half
	}
	return false
}

// ForFile merges the stored segments of the enabled sources: per kind the
// first source (in order) with a certain sane segment of that kind wins;
// only when none is certain, the first with an unsure sane one wins.
func ForFile(ctx context.Context, rd *sql.DB, fileID int64, durationS float64, sources []Source) ([]Public, error) {
	rows, err := rd.QueryContext(ctx, `SELECT source,kind,start_s,end_s,certain FROM segments WHERE file_id=? ORDER BY start_s`, fileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bySource := map[string][]Segment{}
	for rows.Next() {
		s, err := scanSegment(rows)
		if err != nil {
			return nil, err
		}
		if Sane(s, durationS) {
			bySource[s.Source] = append(bySource[s.Source], s)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []Public{}
	for _, u := range merge(bySource, sources) {
		out = append(out, u.Public)
	}
	return out, nil
}

func scanSegment(rows *sql.Rows) (Segment, error) {
	var s Segment
	var kind string
	var end sql.NullFloat64
	var certain int
	if err := rows.Scan(&s.Source, &kind, &s.StartS, &end, &certain); err != nil {
		return s, err
	}
	s.Kind, s.Certain = Kind(kind), certain != 0
	if end.Valid {
		e := end.Float64
		s.EndS = &e
	}
	return s, nil
}

// Used is a segment clients get, with the source it came from.
type Used struct {
	Public
	Source string `json:"source"`
}

// merge picks the segments in use from the sane segments per source (each
// ordered by start), sorted by start.
func merge(bySource map[string][]Segment, sources []Source) []Used {
	out := []Used{}
	taken := map[Kind]bool{}
	// Two passes: a source with a certain segment of a kind wins it from any
	// source before it that is only unsure; only when none is certain the
	// first source with an unsure one wins. A winner gives all its rows of
	// that kind.
	for _, wantCertain := range []bool{true, false} {
		for _, src := range sources {
			if !src.Enabled {
				continue
			}
			var kinds []Kind
			for _, s := range bySource[src.ID] {
				if taken[s.Kind] {
					continue
				}
				if wantCertain && !hasCertain(bySource[src.ID], s.Kind) {
					continue
				}
				kinds = append(kinds, s.Kind)
				out = append(out, Used{Public{Kind: s.Kind, StartS: s.StartS, EndS: s.EndS,
					Auto: s.Certain && (s.Kind == KindRecap || s.Kind == KindCredits)}, src.ID})
			}
			for _, k := range kinds {
				taken[k] = true
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartS < out[j].StartS })
	return out
}

// Row is one stored segment in a Report.
type Row struct {
	Kind    Kind     `json:"kind"`
	StartS  float64  `json:"startS"`
	EndS    *float64 `json:"endS"`
	Certain bool     `json:"certain"`
	Used    bool     `json:"used"`
	Fits    bool     `json:"fits"`
}

// SourceReport is what one source has for a file.
type SourceReport struct {
	ID        string
	Enabled   bool
	Result    string    // "" = never looked up; else segment_lookups.result
	CheckedAt time.Time // zero = never
	Rows      []Row     // ordered by start; never nil
}

// FileReport is what Report says about one file; both slices are never nil.
type FileReport struct {
	Used    []Used
	Sources []SourceReport
}

type lookup struct {
	result    string
	checkedAt time.Time
}

// Report says per file what each source has and what is used. files maps a
// file id to its duration in seconds (0 = unknown). Every id in files gets
// an entry, listing every source in the given order (disabled ones too).
func Report(ctx context.Context, rd *sql.DB, files map[int64]float64, sources []Source) (map[int64]FileReport, error) {
	out := make(map[int64]FileReport, len(files))
	if len(files) == 0 {
		return out, nil
	}
	ids := make([]any, 0, len(files))
	marks := ""
	for id := range files {
		if marks != "" {
			marks += ","
		}
		marks += "?"
		ids = append(ids, id)
	}
	segs := map[int64]map[string][]Segment{}
	rows, err := rd.QueryContext(ctx, `SELECT file_id,source,kind,start_s,end_s,certain FROM segments WHERE file_id IN (`+marks+`) ORDER BY start_s`, ids...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var fid int64
		var s Segment
		var kind string
		var end sql.NullFloat64
		var certain int
		if err := rows.Scan(&fid, &s.Source, &kind, &s.StartS, &end, &certain); err != nil {
			return nil, err
		}
		s.Kind, s.Certain = Kind(kind), certain != 0
		if end.Valid {
			e := end.Float64
			s.EndS = &e
		}
		if segs[fid] == nil {
			segs[fid] = map[string][]Segment{}
		}
		segs[fid][s.Source] = append(segs[fid][s.Source], s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	lookups := map[int64]map[string]lookup{}
	lrows, err := rd.QueryContext(ctx, `SELECT file_id,source,checked_at,result FROM segment_lookups WHERE file_id IN (`+marks+`)`, ids...)
	if err != nil {
		return nil, err
	}
	defer lrows.Close()
	for lrows.Next() {
		var fid, at int64
		var src, result string
		if err := lrows.Scan(&fid, &src, &at, &result); err != nil {
			return nil, err
		}
		if lookups[fid] == nil {
			lookups[fid] = map[string]lookup{}
		}
		lookups[fid][src] = lookup{result, time.Unix(at, 0)}
	}
	if err := lrows.Err(); err != nil {
		return nil, err
	}
	for id, dur := range files {
		sane := map[string][]Segment{}
		for src, list := range segs[id] {
			for _, s := range list {
				if Sane(s, dur) {
					sane[src] = append(sane[src], s)
				}
			}
		}
		used := merge(sane, sources)
		rep := FileReport{Used: used, Sources: make([]SourceReport, 0, len(sources))}
		for _, src := range sources {
			sr := SourceReport{ID: src.ID, Enabled: src.Enabled, Rows: []Row{}}
			if l, ok := lookups[id][src.ID]; ok {
				sr.Result, sr.CheckedAt = l.result, l.checkedAt
			}
			for _, s := range segs[id][src.ID] {
				r := Row{Kind: s.Kind, StartS: s.StartS, EndS: s.EndS, Certain: s.Certain, Fits: Sane(s, dur)}
				for _, u := range used {
					if u.Source == src.ID && u.Kind == s.Kind && u.StartS == s.StartS && sameEnd(u.EndS, s.EndS) {
						r.Used = true
						break
					}
				}
				sr.Rows = append(sr.Rows, r)
			}
			rep.Sources = append(rep.Sources, sr)
		}
		out[id] = rep
	}
	return out, nil
}

func sameEnd(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// hasCertain reports whether segs has a certain segment of kind k.
func hasCertain(segs []Segment, k Kind) bool {
	for _, s := range segs {
		if s.Kind == k && s.Certain {
			return true
		}
	}
	return false
}
