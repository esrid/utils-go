package pagination

import (
	"net/url"
	"testing"
)

func TestParse(t *testing.T) {
	cases := []struct {
		raw  string
		want Page
		bad  bool
	}{
		{"", Page{20, 0}, false},
		{"limit=5&offset=8", Page{5, 8}, false},
		{"limit=0", Page{}, true},
		{"limit=200", Page{}, true},
		{"limit=2&limit=3", Page{}, true},
		{"offset=-1", Page{}, true},
		{"offset=1000", Page{20, 1000}, false},
		{"offset=1001", Page{}, true},
		{"offset=wrong", Page{}, true},
	}
	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			q, err := url.ParseQuery(tc.raw)
			if err != nil {
				t.Fatal(err)
			}
			got, err := Parse(q, 20, 100, 1000)
			if (err != nil) != tc.bad {
				t.Fatalf("error: %v", err)
			}
			if !tc.bad && got != tc.want {
				t.Fatalf("got %+v want %+v", got, tc.want)
			}
		})
	}
}
