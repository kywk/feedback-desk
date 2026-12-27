package git

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func (d *Delivery) request(ctx context.Context, path string, in []byte, typ string, status int) ([]byte, http.Header, error) {
	method := "GET"
	if in != nil {
		method = "POST"
	}
	req, err := http.NewRequestWithContext(ctx, method, d.b.Origin+path, bytes.NewReader(in))
	if err != nil {
		return nil, nil, ErrStopped
	}
	if typ == "application/json" {
		req.Header.Set("PRIVATE-TOKEN", d.b.Token)
	} else {
		req.SetBasicAuth("oauth2", d.b.Token)
	}
	if in != nil {
		req.Header.Set("Content-Type", typ)
	}
	client := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{RootCAs: d.roots, MinVersion: tls.VersionTLS12}}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, ErrStopped
	}
	defer resp.Body.Close()
	if resp.StatusCode != status {
		return nil, nil, ErrStopped
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20+1))
	if err != nil || len(raw) > 8<<20 {
		return nil, nil, ErrStopped
	}
	return raw, resp.Header, nil
}

// GitLab responses include extension fields. Reject ambiguous objects even
// when encoding/json would silently take the last spelling of a field.
func unique(dec *json.Decoder, depth int) bool {
	if depth > 64 {
		return false
	}
	t, err := dec.Token()
	if err != nil {
		return false
	}
	if t != json.Delim('{') && t != json.Delim('[') {
		return true
	}
	seen := map[string]bool{}
	for dec.More() {
		if t == json.Delim('{') {
			k, err := dec.Token()
			name, ok := k.(string)
			key := strings.ToLower(name)
			if err != nil || !ok || seen[key] {
				return false
			}
			seen[key] = true
		}
		if !unique(dec, depth+1) {
			return false
		}
	}
	_, err = dec.Token()
	return err == nil
}

func (d *Delivery) api(ctx context.Context, path string, in []byte, out any) http.Header {
	status := 200
	if in != nil {
		status = 201
	}
	raw, h, err := d.request(ctx, fmt.Sprintf("/api/v4/projects/%d", d.b.ProjectID)+path, in, "application/json", status)
	if err != nil || !utf8.Valid(raw) || !unique(json.NewDecoder(bytes.NewReader(raw)), 0) || json.Unmarshal(raw, out) != nil {
		return nil
	}
	return h
}

func (d *Delivery) project(ctx context.Context) bool {
	var p struct {
		ID   int64
		Path string `json:"path_with_namespace"`
	}
	return d.api(ctx, "", nil, &p) != nil && p.ID == d.b.ProjectID && p.Path == d.b.ProjectPath
}

func (d *Delivery) head(ctx context.Context, name, commit string) bool {
	var b struct {
		Name   string
		Commit struct{ ID string }
	}
	return d.api(ctx, "/repository/branches/"+url.PathEscape(name), nil, &b) != nil && b.Name == name && b.Commit.ID == commit
}

func pkt(s string) string { return fmt.Sprintf("%04x%s", len(s)+4, s) }
func (d *Delivery) advertised(data string, l Intent) bool {
	refs, ok := strings.CutPrefix(data, pkt("# service=git-receive-pack\n")+"0000")
	if !ok {
		return false
	}
	seen := map[string]string{}
	for refs != "0000" {
		if len(refs) < 5 {
			return false
		}
		n, err := strconv.ParseUint(refs[:4], 16, 16)
		if err != nil || n < 5 || int(n) > len(refs) {
			return false
		}
		line := strings.TrimSuffix(refs[4:n], "\n")
		refs = refs[n:]
		if len(seen) == 0 {
			var caps string
			line, caps, ok = strings.Cut(line, "\x00")
			if !ok || !strings.Contains(" "+caps+" ", " report-status ") {
				return false
			}
			for _, c := range strings.Fields(caps) {
				if strings.HasPrefix(c, "object-format=") && c != "object-format="+objectFormat(l) {
					return false
				}
			}
		}
		hash, name, ok := strings.Cut(line, " ")
		if !ok || !oid.MatchString(hash) || len(hash) != len(l.HeadCommit) || !strings.HasPrefix(name, "refs/") || strings.ContainsAny(name, " \x00\r\n") || seen[name] != "" {
			return false
		}
		seen[name] = hash
	}
	return seen["refs/heads/"+d.i.Target.Branch] == d.i.Target.BaseCommit && seen["refs/heads/"+l.Branch] == ""
}

func objectFormat(l Intent) string {
	if len(l.HeadCommit) == 64 {
		return "sha256"
	}
	return "sha1"
}

func (d *Delivery) push(ctx context.Context, l Intent, pack []byte) bool {
	root := "/" + d.b.ProjectPath + ".git/"
	raw, h, err := d.request(ctx, root+"info/refs?service=git-receive-pack", nil, "", 200)
	if err != nil || h.Get("Content-Type") != "application/x-git-receive-pack-advertisement" || !d.advertised(string(raw), l) || !d.beforeWrite(ctx, "push") {
		return false
	}
	ref := "refs/heads/" + l.Branch
	// A zero old OID is receive-pack's create-only compare-and-swap.
	command := strings.Repeat("0", len(l.HeadCommit)) + " " + l.HeadCommit + " " + ref + "\x00report-status object-format=" + objectFormat(l) + "\n"
	result, h, err := d.request(ctx, root+"git-receive-pack", append([]byte(pkt(command)+"0000"), pack...), "application/x-git-receive-pack-request", 200)
	return err == nil && h.Get("Content-Type") == "application/x-git-receive-pack-result" && string(result) == pkt("unpack ok\n")+pkt("ok "+ref+"\n")+"0000"
}
