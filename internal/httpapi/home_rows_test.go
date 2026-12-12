package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

// GET /home carries the new rows; GET /collections/{id} is a collection's
// page (404 item_not_found when the profile sees none of its movies).
func TestHomeRowsAndCollection(t *testing.T) {
	e := newEnv(t)
	_, sesTok, _ := e.tvSession()
	a, _ := e.movie("Alien", probeH264, "")
	b, _ := e.movie("Aliens", probeH264, "")
	if _, err := e.db.Exec(`UPDATE items SET year = 1986 WHERE id = ?`, b); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`UPDATE items SET year = 1979 WHERE id = ?`, a); err != nil {
		t.Fatal(err)
	}
	r, err := e.db.Exec(`INSERT INTO collections(tmdb_id, name, overview, poster) VALUES(8091, 'Alien Collection', 'Xenomorphs.', 'cposter')`)
	if err != nil {
		t.Fatal(err)
	}
	coll, _ := r.LastInsertId()
	if _, err := e.db.Exec(`UPDATE items SET collection_id = ? WHERE id IN (?, ?)`, coll, a, b); err != nil {
		t.Fatal(err)
	}

	w := e.do(e.h, "GET", "/api/v1/home", nil, withBearer(sesTok))
	wantStatus(t, w, 200)
	h := decodeBody[struct {
		ContinueWatching []map[string]any `json:"continueWatching"`
		NewEpisodes      []map[string]any `json:"newEpisodes"`
		Collections      []struct {
			ID     int64             `json:"id"`
			Name   string            `json:"name"`
			Images map[string]string `json:"images"`
			Count  int               `json:"count"`
		} `json:"collections"`
		Favorites     []map[string]any `json:"favorites"`
		Discover      []map[string]any `json:"discover"`
		RecentlyAdded []map[string]any `json:"recentlyAdded"`
	}](t, w)
	if h.NewEpisodes == nil || h.Favorites == nil || h.ContinueWatching == nil {
		t.Fatalf("rows missing: %s", w.Body)
	}
	if len(h.Collections) != 1 || h.Collections[0].ID != coll || h.Collections[0].Count != 2 ||
		h.Collections[0].Name != "Alien Collection" || h.Collections[0].Images["poster"] != "/api/v1/images/cposter" ||
		h.Collections[0].Images["backdrop"] != "" {
		t.Fatalf("collections = %s", w.Body)
	}
	if len(h.Discover) != 2 {
		t.Fatalf("discover = %s", w.Body)
	}

	w = e.do(e.h, "GET", "/api/v1/collections/"+itoa(coll), nil, withBearer(sesTok))
	wantStatus(t, w, 200)
	c := decodeBody[struct {
		ID       int64             `json:"id"`
		Name     string            `json:"name"`
		Overview string            `json:"overview"`
		Images   map[string]string `json:"images"`
		Items    []struct {
			ID int64 `json:"id"`
		} `json:"items"`
	}](t, w)
	if c.ID != coll || c.Name != "Alien Collection" || c.Overview != "Xenomorphs." || c.Images["poster"] != "/api/v1/images/cposter" ||
		len(c.Items) != 2 || c.Items[0].ID != a || c.Items[1].ID != b {
		t.Fatalf("collection = %s", w.Body)
	}

	w = e.do(e.h, "GET", "/api/v1/collections/999", nil, withBearer(sesTok))
	wantStatus(t, w, http.StatusNotFound)
	wantError(t, w, "item_not_found")
	w = e.do(e.h, "GET", "/api/v1/collections/x", nil, withBearer(sesTok))
	wantStatus(t, w, http.StatusNotFound)
	wantError(t, w, "not_found")
	w = e.do(e.h, "GET", "/api/v1/collections/"+itoa(coll), nil)
	wantStatus(t, w, http.StatusUnauthorized)
}

// GET /screensaver lists titles with a backdrop; it needs a session.
func TestScreensaver(t *testing.T) {
	e := newEnv(t)
	_, sesTok, _ := e.tvSession()
	a, _ := e.movie("Alien", probeH264, "")
	e.movie("Aliens", probeH264, "") // no backdrop
	if _, err := e.db.Exec(`UPDATE items SET backdrop = 'bk' WHERE id = ?`, a); err != nil {
		t.Fatal(err)
	}
	w := e.do(e.h, "GET", "/api/v1/screensaver", nil, withBearer(sesTok))
	wantStatus(t, w, 200)
	got := decodeBody[struct {
		Items []struct {
			ID int64 `json:"id"`
		} `json:"items"`
	}](t, w)
	if len(got.Items) != 1 || got.Items[0].ID != a {
		t.Fatalf("items = %+v, want only %d", got.Items, a)
	}
	wantStatus(t, e.do(e.h, "GET", "/api/v1/screensaver", nil), http.StatusUnauthorized)
}

// GET /items/{id}/related: a movie's collection and similar movies;
// similar is [] and collection absent without them; 404 item_not_found
// for a title the profile cannot see.
func TestItemRelated(t *testing.T) {
	e := newEnv(t)
	_, sesTok, pid := e.tvSession()
	a, _ := e.movie("Alien", probeH264, "")
	b, _ := e.movie("Aliens", probeH264, "")
	other, _ := e.movie("Predator", probeH264, "")
	bare, _ := e.movie("Bare", probeH264, "")
	r, err := e.db.Exec(`INSERT INTO collections(tmdb_id, name) VALUES(8091, 'Alien Collection')`)
	if err != nil {
		t.Fatal(err)
	}
	coll, _ := r.LastInsertId()
	if _, err := e.db.Exec(`UPDATE items SET collection_id = ? WHERE id IN (?, ?)`, coll, a, b); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`INSERT INTO genres(id, name) VALUES(878, 'Science Fiction')`); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{a, b, other} {
		if _, err := e.db.Exec(`INSERT INTO item_genres(item_id, genre_id, position) VALUES(?, 878, 0)`, id); err != nil {
			t.Fatal(err)
		}
	}

	w := e.do(e.h, "GET", "/api/v1/items/"+itoa(a)+"/related", nil, withBearer(sesTok))
	wantStatus(t, w, 200)
	got := decodeBody[struct {
		Collection *struct {
			ID    int64  `json:"id"`
			Name  string `json:"name"`
			Items []struct {
				ID    int64  `json:"id"`
				Title string `json:"title"`
			} `json:"items"`
		} `json:"collection"`
		Similar []struct {
			ID int64 `json:"id"`
		} `json:"similar"`
	}](t, w)
	if got.Collection == nil || got.Collection.ID != coll || got.Collection.Name != "Alien Collection" ||
		len(got.Collection.Items) != 1 || got.Collection.Items[0].ID != b || got.Collection.Items[0].Title != "Aliens" ||
		len(got.Similar) != 1 || got.Similar[0].ID != other {
		t.Fatalf("related = %s", w.Body)
	}

	w = e.do(e.h, "GET", "/api/v1/items/"+itoa(bare)+"/related", nil, withBearer(sesTok))
	wantStatus(t, w, 200)
	if body := strings.TrimSpace(w.Body.String()); body != `{"similar":[]}` {
		t.Fatalf("bare movie: body = %s", body)
	}

	e.rate(a, 16)
	e.limit(pid, 12)
	w = e.do(e.h, "GET", "/api/v1/items/"+itoa(a)+"/related", nil, withBearer(sesTok))
	wantStatus(t, w, http.StatusNotFound)
	wantError(t, w, "item_not_found")
	w = e.do(e.h, "GET", "/api/v1/items/9999/related", nil, withBearer(sesTok))
	wantStatus(t, w, http.StatusNotFound)
	wantError(t, w, "item_not_found")
	wantStatus(t, e.do(e.h, "GET", "/api/v1/items/"+itoa(bare)+"/related", nil), http.StatusUnauthorized)
}
