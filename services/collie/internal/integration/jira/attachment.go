package jira

import (
	"context"
	"encoding/json"
	"io"
	"strings"

	"collie/internal/objectstore"
	"collie/internal/source"
	"collie/internal/source/native"
)

func (a *Adapter) OpenAttachment(ctx context.Context, f objectstore.Attachment) (io.ReadCloser, string, error) {
	if strings.ContainsAny(a.route.Endpoint, "#%\\") {
		return nil, "", source.Hidden
	}
	s, e := a.open(ctx, f.Source, "read")
	if e != nil || f.Source.Actor == s.ServiceActor || s.Permissions.Level != "read" {
		return nil, "", source.Hidden
	}
	check := func() (string, error) {
		var issue struct {
			ID     string
			Fields struct {
				Project    named
				Updated    string
				Attachment json.RawMessage
			}
		}
		if s.call("GET", s.issuePath()+"?fields=project,updated,attachment", nil, &issue) != nil {
			return "", source.Hidden
		}
		fields := issue.Fields
		updated := date(fields.Updated)
		if issue.ID != f.Source.ExternalID || fields.Project.ID != f.Source.Project && fields.Project.Key != f.Source.Project || updated.IsZero() || revision(updated) != f.TicketRevision || s.recheck("read") != nil {
			return "", source.Hidden
		}
		return native.AttachmentDigest(fields.Attachment, f)
	}
	return native.OpenFile(ctx, &a.client, f, a.base+"/attachment/content/", "?redirect=false", "Authorization", s.Authorization, check)
}
