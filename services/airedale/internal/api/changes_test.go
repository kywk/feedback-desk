package api

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"testing"
)

func TestChangeCursor(t *testing.T) {
	q := request{org: id(), ws: id(), actor: id(), kind: "session", query: url.Values{}}
	c := changeCursor{Native: 4, External: 9}
	c.Binding = hash(q.ws, q.actor, q.kind, c.Native, c.External)
	data, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	q.query.Set("cursor", base64.RawURLEncoding.EncodeToString(data))
	if q.changeCursor() != c {
		t.Fatal("lost independent offsets")
	}
	q.actor = id()
	defer func() {
		if recover() == nil {
			t.Fatal("cursor reused across actors")
		}
	}()
	q.changeCursor()
}
