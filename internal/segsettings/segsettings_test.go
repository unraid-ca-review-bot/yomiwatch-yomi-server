package segsettings

import (
	"slices"
	"testing"
)

func TestKinds(t *testing.T) {
	for _, c := range []struct {
		set  map[string]string
		want []string
	}{
		{nil, []string{"movie", "episode"}},
		{map[string]string{KeyMovies: "off"}, []string{"episode"}},
		{map[string]string{KeySeries: "off"}, []string{"movie"}},
		{map[string]string{KeyMovies: "off", KeySeries: "off"}, nil},
		{map[string]string{KeyMovies: "on", KeySeries: ""}, []string{"movie", "episode"}},
	} {
		get := func(k string) (string, bool) { v, ok := c.set[k]; return v, ok }
		if got := Kinds(get); !slices.Equal(got, c.want) {
			t.Errorf("%v: Kinds = %v, want %v", c.set, got, c.want)
		}
	}
}
