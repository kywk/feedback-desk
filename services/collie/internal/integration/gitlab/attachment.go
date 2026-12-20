package gitlab

import (
	"context"
	"io"
	"reflect"
	"strings"

	"collie/internal/objectstore"
	"collie/internal/source"
	"collie/internal/source/native"
)

func (a *Adapter) OpenAttachment(ctx context.Context, f objectstore.Attachment) (io.ReadCloser, string, error) {
	g, e := a.connect(ctx, f.Source)
	if e != nil || !g.Binding.Staff || f.Source.Actor == g.ServiceID {
		return nil, "", source.Hidden
	}
	check := func() (string, error) {
		r, e := g.read(f.Source.ExternalID)
		if e != nil || r.snap.Version != f.TicketRevision {
			return "", source.Hidden
		}
		live, err := a.access.Resolve(ctx, a.route, f.Source)
		if err != nil || !reflect.DeepEqual(live, g.Session) {
			return "", source.Hidden
		}
		return native.AttachmentDigest(r.Attachments, f)
	}
	prefix := strings.TrimSuffix(a.route.Endpoint, "/") + "/api/v4" + g.project() + "/uploads/"
	return native.OpenFile(ctx, &a.client, f, prefix, "", "PRIVATE-TOKEN", g.Token, check)
}
