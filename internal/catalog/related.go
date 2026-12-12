package catalog

import (
	"context"
	"database/sql"
	"fmt"
)

// Related are the rows under a movie's detail page.
type Related struct {
	Collection *RelatedCollection `json:"collection,omitempty"`
	Similar    []Item             `json:"similar"`
}

// RelatedCollection is the movie's collection with its other movies.
type RelatedCollection struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Items []Item `json:"items"`
}

// Related returns the rows related to item id for the profile. For a movie:
// its collection's other movies the profile may see, by year (unknown
// last) then title, absent when there are none; and up to rowLimit
// visible movies sharing at least one genre ("More like this"), without
// the movie and its collection's movies, most shared genres first, then
// not watched before watched, then newest added. Any other kind has no
// rows. ErrNotFound when the profile cannot see the item (as Detail).
func (c *Catalog) Related(ctx context.Context, profileID, id int64) (Related, error) {
	kind, err := c.allowedKind(ctx, profileID, id)
	if err != nil {
		return Related{}, err
	}
	out := Related{Similar: []Item{}}
	if kind != "movie" {
		return out, nil
	}
	var colID sql.NullInt64
	var colName sql.NullString
	if err := c.rd.QueryRowContext(ctx, `SELECT i.collection_id, col.name FROM items i
		LEFT JOIN collections col ON col.id = i.collection_id WHERE i.id = ?`, id).Scan(&colID, &colName); err != nil {
		return Related{}, fmt.Errorf("look up collection of item: %w", err)
	}
	notInCollection := ``
	args := []any{id, id}
	if colID.Valid {
		items, err := c.query(ctx, profileID, `WHERE i.kind = 'movie' AND i.collection_id = ? AND i.id != ? AND `+visibleCond+`
			ORDER BY COALESCE(i.year, 0) = 0, i.year, i.sort_title, i.id`, colID.Int64, id)
		if err != nil {
			return Related{}, err
		}
		if len(items) > 0 && colName.Valid {
			out.Collection = &RelatedCollection{ID: colID.Int64, Name: colName.String, Items: items}
		}
		notInCollection = ` AND i.collection_id IS NOT ?`
		args = append(args, colID.Int64)
	}
	// sg: the number of genres each movie shares with this one.
	out.Similar, err = c.query(ctx, profileID, `JOIN (SELECT g1.item_id, COUNT(*) AS n FROM item_genres g1
			JOIN item_genres g2 ON g2.genre_id = g1.genre_id AND g2.item_id = ? GROUP BY g1.item_id) sg ON sg.item_id = i.id
		WHERE i.kind = 'movie' AND i.id != ?`+notInCollection+` AND `+visibleCond+`
		ORDER BY sg.n DESC, COALESCE(p.watched, 0), `+SortAdded+` DESC, i.id DESC LIMIT ?`, append(args, rowLimit)...)
	if err != nil {
		return Related{}, err
	}
	return out, nil
}
