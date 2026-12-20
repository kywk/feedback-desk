package native

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"

	"collie/internal/objectstore"
	"collie/internal/source"
)

var attachmentID = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)
var digest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// Match only authoritative issue metadata, never links in user text.
func AttachmentDigest(raw json.RawMessage, a objectstore.Attachment) (string, error) {
	var files []struct {
		ID               json.Number
		Size             *int64
		Revision, Digest string
	}
	if json.Unmarshal(raw, &files) != nil {
		return "", source.Hidden
	}
	var found string
	for _, f := range files {
		if f.ID.String() != a.Ref {
			continue
		}
		if found != "" || f.Size == nil || *f.Size != a.Size || f.Revision != a.Revision || !digest.MatchString(f.Digest) {
			return "", source.Hidden
		}
		found = f.Digest
	}
	if found == "" {
		return "", source.Hidden
	}
	return found, nil
}

// OpenFile uses the adapter's redirect-disabled client and fixed API prefix.
// OnDemand consumes through EOF, then checks length, digest and live ticket.
func OpenFile(ctx context.Context, client *http.Client, a objectstore.Attachment, prefix, suffix, header, token string, check func() (string, error)) (io.ReadCloser, string, error) {
	if !attachmentID.MatchString(a.Ref) || a.Size < 0 || a.Size > 16<<20 || a.Revision == "" || a.TicketRevision == "" {
		return nil, "", source.Hidden
	}
	want, err := check()
	if err != nil {
		return nil, "", source.Hidden
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, prefix+a.Ref+suffix, nil)
	if err != nil {
		return nil, "", source.Hidden
	}
	req.Header.Set(header, token)
	req.Header.Set("Accept-Encoding", "identity")
	res, err := client.Do(req)
	if err != nil {
		return nil, "", source.Hidden
	}
	if res.StatusCode != http.StatusOK || res.ContentLength >= 0 && res.ContentLength != a.Size || res.Header.Get("Content-Encoding") != "" {
		res.Body.Close()
		return nil, "", source.Hidden
	}
	return &checkedBody{res.Body, want, check}, want, nil
}

type checkedBody struct {
	io.ReadCloser
	want  string
	check func() (string, error)
}

func (b *checkedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF {
		if got, e := b.check(); e != nil || got != b.want {
			return n, source.Hidden
		}
	}
	return n, err
}
