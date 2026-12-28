package tracker

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Listing must verify the account once, stay within the reader limit, and drop
// revoked, filtered and foreign issues without hiding the others.
func TestReadMatching(t *testing.T) {
	const total = 24
	var identity, project, active, peak atomic.Int32
	c := fixture(t, "gitlab_com", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v4/user":
			identity.Add(1)
			fmt.Fprint(w, `{"id":9,"state":"active"}`)
			return
		case "/api/v4/projects/7":
			project.Add(1)
			fmt.Fprint(w, `{"id":7}`)
			return
		}
		now := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); now > old && !peak.CompareAndSwap(old, now); old = peak.Load() {
		}
		time.Sleep(5 * time.Millisecond)
		id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		switch {
		case strings.HasSuffix(r.URL.Path, "/notes"):
			fmt.Fprint(w, `[]`)
		case strings.HasPrefix(r.URL.Path, "/api/v4/issues/"):
			home := 7
			if id == "3" {
				home = 8
			}
			fmt.Fprintf(w, `{"id":%s,"iid":%s,"project_id":%d}`, id, id, home)
		case id == "2":
			w.WriteHeader(403)
		default:
			label := "keep"
			if id == "4" {
				label = "drop"
			}
			fmt.Fprintf(w, `{"id":%s,"iid":%s,"project_id":7,"author":{"id":9},"state":"opened","confidential":false,"title":"t","labels":[%q],"created_at":%q,"updated_at":%q}`, id, id, label, stamp, stamp)
		}
	})
	ids := []string{"bad"}
	for i := range total {
		ids = append(ids, fmt.Sprint(i+1))
	}
	got, err := ReadMatching(t.Context(), c, ids, json.RawMessage(`{"filters":{"labels":["keep"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != total-3 {
		t.Fatalf("got %d issues", len(got))
	}
	for _, hidden := range []string{"bad", "2", "3", "4"} {
		if _, ok := got[hidden]; ok {
			t.Fatal("returned hidden issue", hidden)
		}
	}
	for id, issue := range got {
		if issue.ID != id {
			t.Fatal("mixed issues", id, issue.ID)
		}
	}
	if identity.Load() != 1 || project.Load() != 1 {
		t.Fatal("repeated identity checks", identity.Load(), project.Load())
	}
	if p := peak.Load(); p < 2 || p > readers {
		t.Fatal("reader limit", p)
	}
	c.ActorID = "8"
	if got, err := ReadMatching(t.Context(), c, ids, json.RawMessage(`{}`)); err != ErrDenied || got != nil {
		t.Fatal("accepted another account")
	}
}
