package ticket

import (
	"net/http/httptest"
	"testing"
)

func TestTicketFilters(t *testing.T) {
	d := obj{"displayKey": "A-1", "summary": "行動版", "description": "Save Error", "externalId": "EXT", "status": "open", "labels": []any{"UI"}}
	for query, want := range map[string]bool{
		"": true, "limit=25&cursor=opaque": true,
		"keyword=a-1+行動版": true, "keyword=ERROR+ext": true, "keyword=missing": false,
		"projectRef=web&label=UI&status=open": true,
		"projectRef=other":                    false, "label=ui": false, "label=UI&status=closed": false,
	} {
		s := request{query: httptest.NewRequest("GET", "/tickets?"+query, nil).URL.Query(), binding: binding{project: "web"}}
		if s.matches(d) != want {
			t.Errorf("query %q: want %t", query, want)
		}
	}
}

func BenchmarkTicketFilters(b *testing.B) {
	s := request{r: httptest.NewRequest("GET", "/tickets?keyword=error&limit=25&status=open&label=UI", nil)}
	d := obj{"displayKey": "A-1", "summary": "行動版", "description": "Save Error", "status": "open", "labels": []any{"UI"}}
	for b.Loop() {
		s.query = s.r.URL.Query()
		for range 100 {
			if !s.matches(d) {
				b.Fatal("missing match")
			}
		}
	}
}
