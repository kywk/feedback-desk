package objectstore

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"strings"
	"testing"

	"collie/internal/source"
)

type synthetic struct {
	calls  int
	digest string
}

func (f *synthetic) OpenAttachment(context.Context, Attachment) (io.ReadCloser, string, error) {
	f.calls++
	return io.NopCloser(strings.NewReader("abc")), f.digest, nil
}
func TestOnDemand(t *testing.T) {
	for _, kind := range []string{"jira", "gitlab"} {
		a := Attachment{Source: source.Reference{Kind: kind, Actor: "actor", Connection: "connection", ExternalID: "1"}, Ref: "2", Revision: "v1", TicketRevision: "t1", Size: 3}
		f := &synthetic{digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("abc")))}
		ctx := t.Context()
		if _, e := OnDemand(ctx, f, a, func() error { return source.Hidden }); e == nil || f.calls != 0 {
			t.Fatal("unauthorized fetch")
		}
		checks := 0
		if b, e := OnDemand(ctx, f, a, func() error {
			checks++
			if checks == 2 {
				return source.Hidden
			}
			return nil
		}); e == nil || b != nil {
			t.Fatal("revoked")
		}
		allow := func() error { return nil }
		if b, e := OnDemand(ctx, f, a, allow); e != nil || string(b) != "abc" || f.calls != 2 {
			t.Fatal("read")
		}
		f.digest = "wrong"
		if b, e := OnDemand(ctx, f, a, allow); e == nil || b != nil {
			t.Fatal("bad digest")
		}
	}
}
