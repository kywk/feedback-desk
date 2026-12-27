package review

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"
)

// Grant is a single operator-provisioned authorization. Never populate it
// from ticket content, model output, or a stored engineering snapshot.
type Grant struct {
	OrganizationID string    `json:"organizationId"`
	WorkspaceID    string    `json:"workspaceId"`
	RepositoryID   string    `json:"repositoryId"`
	Branch         string    `json:"branch"`
	BaseCommit     string    `json:"baseCommit"`
	AllowedPaths   []string  `json:"allowedPaths"`
	PolicyVersion  int64     `json:"policyVersion"`
	Risk           string    `json:"risk"`
	ExpiresAt      time.Time `json:"expiresAt"`
	Digest         string    `json:"-"`
}

// CurrentGrant reopens the private file for every check, including recovery.
// A missing, ambiguous or expired configuration leaves only human review.
func CurrentGrant() Grant {
	path := os.Getenv("AIREDALE_REPAIR_PREAUTH")
	if !filepath.IsAbs(path) {
		return Grant{}
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil || real != path {
		return Grant{}
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode() != 0600 || info.Size() > 64<<10 {
		return Grant{}
	}
	stat := info.Sys().(*syscall.Stat_t)
	if stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 {
		return Grant{}
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return Grant{}
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		return Grant{}
	}
	raw, err := io.ReadAll(io.LimitReader(f, info.Size()+1))
	if err != nil || int64(len(raw)) != info.Size() {
		return Grant{}
	}
	return decodeGrant(raw)
}

func decodeGrant(raw []byte) Grant {
	var g Grant
	fields := map[string]any{"organizationId": &g.OrganizationID, "workspaceId": &g.WorkspaceID,
		"repositoryId": &g.RepositoryID, "branch": &g.Branch, "baseCommit": &g.BaseCommit,
		"allowedPaths": &g.AllowedPaths, "policyVersion": &g.PolicyVersion, "risk": &g.Risk, "expiresAt": &g.ExpiresAt}
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return Grant{}
	}
	for d.More() {
		tok, err := d.Token()
		key, ok := tok.(string)
		if err != nil || !ok || fields[key] == nil || d.Decode(fields[key]) != nil {
			return Grant{}
		}
		delete(fields, key)
	}
	if tok, err := d.Token(); err != nil || tok != json.Delim('}') || len(fields) != 0 {
		return Grant{}
	}
	if _, err := d.Token(); err != io.EOF || !g.ExpiresAt.After(time.Now()) ||
		!uuid.MatchString(g.OrganizationID) || !uuid.MatchString(g.WorkspaceID) || !uuid.MatchString(g.RepositoryID) ||
		g.Branch == "" || g.BaseCommit == "" || len(g.AllowedPaths) == 0 || g.PolicyVersion < 1 || (g.Risk != "R1" && g.Risk != "R2") {
		return Grant{}
	}
	g.Digest = fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
	return g
}

// Matches requires the exact ordered file list from the validated node export.
func (g Grant) Matches(org, ws, branch string, paths []string, p Plan) bool {
	return g.Digest != "" && g.ExpiresAt.After(time.Now()) && g.OrganizationID == org && g.WorkspaceID == ws &&
		g.PolicyVersion == p.PolicyVersion && g.Risk == p.Risk && len(p.Bases) == 1 &&
		p.Bases[0] == (Base{RepositoryID: g.RepositoryID, Revision: g.BaseCommit}) &&
		g.Branch == branch && slices.Equal(g.AllowedPaths, paths) && p.IndependentReview &&
		p.Evidence.IndependentRef != "" && p.Evidence.IndependentRef != p.Revision && slices.Equal(p.Evidence.Refs, []string{p.Revision})
}
