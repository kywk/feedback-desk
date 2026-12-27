package git

import (
	"bytes"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"
)

type project struct {
	OrganizationID, WorkspaceID, RepositoryID string
	Origin, ProjectPath, Token                string
	Environment, EnvironmentID, CAFile        string
	ProjectID                                 int64
}

func safeName(s string) bool {
	for _, p := range strings.Split(s, "/") {
		if !segment.MatchString(p) || strings.Contains(p, "..") || strings.HasSuffix(p, ".") || strings.HasSuffix(p, ".lock") {
			return false
		}
	}
	return true
}

func (d *Delivery) configure() bool {
	path := os.Getenv("AIREDALE_GIT_PROJECTS")
	real, e := filepath.EvalSymlinks(path)
	if e != nil || !filepath.IsAbs(path) || path != real {
		return false
	}
	f, e := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return false
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || st.Mode() != 0600 || st.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) || st.Sys().(*syscall.Stat_t).Nlink != 1 {
		return false
	}
	raw, e := io.ReadAll(io.LimitReader(f, 1<<20+1))
	if e != nil || len(raw) > 1<<20 || !utf8.Valid(raw) || !unique(json.NewDecoder(bytes.NewReader(raw)), 0) {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var projects []project
	if dec.Decode(&projects) != nil || dec.Decode(new(any)) != io.EOF {
		return false
	}
	found := false
	for _, b := range projects {
		if b.OrganizationID == d.i.Scope.OrganizationID && b.WorkspaceID == d.i.Scope.WorkspaceID && b.RepositoryID == d.i.Target.RepositoryID {
			if found {
				return false
			}
			found = true
			d.b = b
		}
	}
	b := d.b
	u, e := url.Parse(b.Origin)
	if !found || e != nil || u.Hostname() == "" || b.Origin != u.Scheme+"://"+u.Host ||
		b.ProjectID <= 0 || !safeName(b.ProjectPath) || !strings.Contains(b.ProjectPath, "/") ||
		!safeName(b.Environment) || !id.MatchString(b.EnvironmentID) ||
		strings.TrimSpace(b.Token) == "" || strings.ContainsAny(b.Token, "\r\n") {
		return false
	}
	if d.i.Locator == "" {
		if !net.ParseIP(u.Hostname()).IsLoopback() || u.Scheme != "http" && u.Scheme != "https" {
			return false
		}
	} else if u.Scheme != "https" || d.i.Locator != b.Origin+"/"+b.ProjectPath {
		return false
	}
	if b.CAFile != "" {
		if !filepath.IsAbs(b.CAFile) {
			return false
		}
		pem, e := os.ReadFile(b.CAFile)
		d.roots = x509.NewCertPool()
		if e != nil || !d.roots.AppendCertsFromPEM(pem) {
			return false
		}
	}
	return true
}
