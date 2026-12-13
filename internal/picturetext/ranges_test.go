package picturetext

import (
	"reflect"
	"testing"
)

func TestRanges(t *testing.T) {
	_, T := false, true
	cases := []struct {
		name string
		in   []bool
		want []Range
	}{
		{"empty", nil, nil},
		{"single", []bool{false, false, T, false}, nil},
		{"two frames", []bool{false, false, T, T, false}, []Range{{750, 1750}}},
		{"gap of one", []bool{false, false, T, T, false, T, T}, []Range{{750, 3250}}},
		{"gap of two", []bool{false, false, T, T, false, false, T, T}, []Range{{750, 1750}, {2750, 3750}}},
		{"from start", []bool{T, T}, []Range{{0, 750}}},
	}
	for _, c := range cases {
		if got := Ranges(c.in, 500); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}
