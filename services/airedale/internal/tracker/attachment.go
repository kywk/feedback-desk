package tracker

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

type file struct {
	ID                                            json.Number
	Filename, Name, MimeType, ContentType, Digest string
	Size                                          *int64
}

// Accept only issue-scoped metadata. Markdown links and content URLs are
// untrusted and never select a download destination.
func (i *Issue) files(files []file) error {
	seen := map[string]bool{}
	for _, f := range files {
		id := f.ID.String()
		if f.Filename == "" {
			f.Filename = f.Name
		}
		if f.MimeType == "" {
			f.MimeType = f.ContentType
		}
		if !decimal.MatchString(id) || seen[id] || f.Size == nil || *f.Size < 0 || f.Filename == "" || strings.ContainsAny(f.Filename, "/\\\x00\r\n") || strings.ContainsAny(f.MimeType, "\r\n") {
			return ErrDenied
		}
		seen[id] = true
		i.Attachments = append(i.Attachments, Attachment{ID: id, Name: f.Filename, ContentType: f.MimeType, Size: *f.Size, digest: f.Digest})
	}
	return nil
}

func Download(ctx context.Context, c Config, id, attachmentID string) ([]byte, error) {
	if c.ActorID == "" {
		return nil, ErrDenied
	}
	s, e := connect(ctx, c, true)
	if e != nil {
		return nil, e
	}
	i, e := s.read(id)
	if e != nil {
		return nil, e
	}
	if c.ExpectedRevision != "" && c.ExpectedRevision != i.Revision {
		return nil, ErrConflict
	}
	idx := slices.IndexFunc(i.Attachments, func(f Attachment) bool { return f.ID == attachmentID })
	if idx < 0 {
		return nil, ErrDenied
	}
	f := i.Attachments[idx]
	if f.Size > 16<<20 {
		return nil, ErrDenied
	}
	route := "/attachment/content/" + f.ID + "?redirect=false"
	if c.Kind == "gitlab" {
		route = s.projectPath() + "/uploads/" + f.ID
	}
	data, h, e := s.request(route, nil, f.Size)
	if e != nil {
		return nil, e
	}
	if int64(len(data)) != f.Size || h.Get("Content-Encoding") != "" || f.digest != "" && f.digest != fmt.Sprintf("sha256:%x", sha256.Sum256(data)) {
		return nil, ErrConflict
	}
	c.ActorID = s.actor
	live, e := Read(ctx, c, id)
	if e != nil {
		return nil, e
	}
	if live.Revision != i.Revision || !slices.Contains(live.Attachments, f) {
		return nil, ErrConflict
	}
	return data, nil
}
