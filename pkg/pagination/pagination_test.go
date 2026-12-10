package pagination

import (
	"net/url"
	"testing"
)

func TestParse(t *testing.T) {
	sortable := map[string]string{"fullName": "u.full_name"}
	p, err := Parse(url.Values{"page": {"2"}, "size": {"500"}, "sort": {"fullName,desc"}, "q": {" ani "}}, sortable, "fullName,asc")
	if err != nil {
		t.Fatal(err)
	}
	if p.Page != 2 || p.Size != MaxSize || p.OrderBy() != "u.full_name DESC" || p.Q != "ani" || p.Offset() != 200 {
		t.Fatalf("unexpected params: %+v", p)
	}
	for _, bad := range []url.Values{{"page": {"-1"}}, {"size": {"0"}}, {"sort": {"password,asc"}}, {"sort": {"fullName,up"}}} {
		if _, err := Parse(bad, sortable, "fullName,asc"); err == nil {
			t.Errorf("expected error for %v", bad)
		}
	}
	page := NewPage([]int(nil), Params{Page: 0, Size: 20}, 41)
	if page.TotalPages != 3 || page.Items == nil {
		t.Fatalf("unexpected page: %+v", page)
	}
	if EscapeLike(`50%_a\b`) != `50\%\_a\\b` {
		t.Fatalf("bad escape: %s", EscapeLike(`50%_a\b`))
	}
}
