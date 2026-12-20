package objectstore

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"

	"collie/internal/source"
)

// Attachment is metadata only. Ref is an opaque source ID, never a fetch URL.
type Attachment struct {
	Source                        source.Reference
	TicketRevision, Ref, Revision string
	Size                          int64
}

// ExternalReader must check the delegated actor's access to this exact
// issue, file and revision and return the source digest with the stream.
type ExternalReader interface {
	OpenAttachment(context.Context, Attachment) (io.ReadCloser, string, error)
}

// OnDemand never persists external content. Recheck the live ticket before
// fetching and before returning bytes, including after a slow transfer.
func OnDemand(ctx context.Context, r ExternalReader, a Attachment, check func() error) ([]byte, error) {
	if r == nil || check == nil || (a.Source.Kind != "jira" && a.Source.Kind != "gitlab") || a.Source.Actor == "" || a.Source.ExternalID == "" || a.Source.Connection == "" || a.TicketRevision == "" || a.Ref == "" || a.Revision == "" || a.Size < 0 || a.Size > 16<<20 || ctx.Err() != nil || check() != nil {
		return nil, unavailable
	}
	body, want, e := r.OpenAttachment(ctx, a)
	if e != nil || body == nil {
		return nil, unavailable
	}
	defer body.Close()
	b, e := io.ReadAll(io.LimitReader(body, a.Size+1))
	if e != nil || int64(len(b)) != a.Size || fmt.Sprintf("sha256:%x", sha256.Sum256(b)) != want || ctx.Err() != nil || check() != nil {
		return nil, unavailable
	}
	return b, nil
}
