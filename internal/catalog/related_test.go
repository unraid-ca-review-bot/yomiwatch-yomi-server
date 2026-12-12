package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
)

// The collection row: the movie's collection without the movie itself, by
// year then title; absent when no other movie of it is visible.
func TestRelatedCollection(t *testing.T) {
	c, s := newSeed(t)
	ctx := t.Context()
	pid := s.profile("Anna")
	kid := s.profile("Kid")
	if _, err := s.d.Exec(`UPDATE profiles SET max_age = 12 WHERE id = ?`, kid); err != nil {
		t.Fatal(err)
	}
	a, b, c3 := s.movie("Alien"), s.movie("Aliens"), s.movie("Alien 3")
	s.year(a, 1979)
	s.year(b, 1986)
	s.year(c3, 1992)
	s.rate(a, 6)
	s.rate(b, 16)
	s.rate(c3, 16)
	coll := s.collection(8091, "Alien Collection", c3, a, b)

	got, err := c.Related(ctx, pid, b)
	if err != nil {
		t.Fatal(err)
	}
	if got.Collection == nil || got.Collection.ID != coll || got.Collection.Name != "Alien Collection" {
		t.Fatalf("collection = %+v", got.Collection)
	}
	if w := []int64{a, c3}; !slices.Equal(ids(got.Collection.Items), w) {
		t.Fatalf("collection items = %v, want %v", ids(got.Collection.Items), w)
	}

	// The kid sees only Alien: it is the only visible movie, no row.
	got, err = c.Related(ctx, kid, a)
	if err != nil {
		t.Fatal(err)
	}
	if got.Collection != nil {
		t.Fatalf("kid: collection = %+v, want none", got.Collection)
	}
	// A movie the profile cannot see is not found.
	if _, err := c.Related(ctx, kid, b); !errors.Is(err, ErrNotFound) {
		t.Fatalf("hidden movie: err = %v, want ErrNotFound", err)
	}
	if _, err := c.Related(ctx, pid, 9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown item: err = %v, want ErrNotFound", err)
	}
}

// "More like this": movies sharing a genre, most shared genres first, then
// unwatched before watched, then newest added; without the movie itself,
// the collection's movies, series and titles the profile cannot see.
func TestRelatedSimilar(t *testing.T) {
	c, s := newSeed(t)
	ctx := t.Context()
	pid := s.profile("Anna")
	src := s.movie("Source")
	s.genre(src, 28, 12, 878)
	sibling := s.movie("Sequel")
	s.genre(sibling, 28, 12, 878)
	s.collection(1, "Saga", src, sibling)

	two := s.movie("Two genres")
	s.genre(two, 28, 12)
	oneOld := s.movie("One genre old")
	s.genre(oneOld, 878)
	oneNew := s.movie("One genre new")
	s.genre(oneNew, 28)
	oneWatched := s.movie("One genre watched")
	s.genre(oneWatched, 12, 35)
	twoWatched := s.movie("Two genres watched")
	s.genre(twoWatched, 28, 878)
	none := s.movie("Other genre")
	s.genre(none, 35)
	s.movie("No genres")
	show, _ := s.series("Action show", 1)
	s.genre(show, 28, 12, 878)
	rated := s.movie("Rated 16")
	s.genre(rated, 28, 12, 878)
	s.rate(rated, 16)
	s.addedAt(5000, oneWatched)
	s.addedAt(9000, oneOld) // newest added, though created before oneNew
	if err := c.SetWatched(ctx, pid, oneWatched, true); err != nil {
		t.Fatal(err)
	}
	if err := c.SetWatched(ctx, pid, twoWatched, true); err != nil {
		t.Fatal(err)
	}

	got, err := c.Related(ctx, pid, src)
	if err != nil {
		t.Fatal(err)
	}
	if w := []int64{rated, two, twoWatched, oneOld, oneNew, oneWatched}; !slices.Equal(ids(got.Similar), w) {
		t.Fatalf("similar = %v, want %v", ids(got.Similar), w)
	}

	// Age limits apply to both rows.
	kid := s.profile("Kid")
	if _, err := s.d.Exec(`UPDATE profiles SET max_age = 12 WHERE id = ?`, kid); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{src, two, oneOld, oneNew, oneWatched, twoWatched} {
		s.rate(id, 6)
	}
	s.rate(sibling, 16)
	got, err = c.Related(ctx, kid, src)
	if err != nil {
		t.Fatal(err)
	}
	if got.Collection != nil {
		t.Fatalf("kid: collection = %+v, want none", got.Collection)
	}
	// The kid has watched nothing.
	if w := []int64{twoWatched, two, oneOld, oneWatched, oneNew}; !slices.Equal(ids(got.Similar), w) {
		t.Fatalf("kid: similar = %v, want %v", ids(got.Similar), w)
	}
}

// At most rowLimit similar movies.
func TestRelatedSimilarLimit(t *testing.T) {
	c, s := newSeed(t)
	pid := s.profile("Anna")
	src := s.movie("Source")
	s.genre(src, 28)
	for i := range rowLimit + 3 {
		s.genre(s.movie(fmt.Sprint("Other ", i)), 28)
	}
	got, err := c.Related(t.Context(), pid, src)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Similar) != rowLimit {
		t.Fatalf("similar has %d movies, want %d", len(got.Similar), rowLimit)
	}
}

// A movie without genres or collection, and a series: no rows, and JSON
// with similar as [] and no collection.
func TestRelatedEmpty(t *testing.T) {
	c, s := newSeed(t)
	ctx := t.Context()
	pid := s.profile("Anna")
	bare := s.movie("Bare")
	s.genre(s.movie("Other"), 28)
	show, _ := s.series("Show", 1)
	s.genre(show, 28)
	s.genre(s.movie("Action"), 28)
	for _, id := range []int64{bare, show} {
		got, err := c.Related(ctx, pid, id)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(got)
		if string(b) != `{"similar":[]}` {
			t.Fatalf("item %d: JSON = %s, want {\"similar\":[]}", id, b)
		}
	}
}
