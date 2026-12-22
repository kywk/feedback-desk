package resolutionconfig

import (
	"bytes"
	"collie/internal/agent"
	"collie/internal/platform"
	"collie/internal/verificationagent/remote"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

// The signed assignment contains a digest, never credentials. Only the local
// policy directory may supply the matching immutable private transport config.
var remoteHash = regexp.MustCompile("^[0-9a-f]{64}$")

func (p policy) remoteConfig(s platform.Scope, a assignment) (remote.Config, error) {
	var c remote.Config
	if !remoteHash.MatchString(a.RemoteDigest) {
		return c, agent.ErrDenied
	}
	path := filepath.Join(p.dir, a.RemoteDigest+".transport")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 65536 {
		return c, agent.ErrDenied
	}
	b, err := os.ReadFile(path)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != a.RemoteDigest {
		return c, agent.ErrDenied
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil || d.Decode(new(any)) != io.EOF || c.Org != s.OrganizationID.String() || c.Workspace != s.WorkspaceID.String() || c.Role != "qa" || c.Endpoint != a.Endpoint || c.Provider != a.Provider || c.Alias != a.Target || !c.Valid() {
		return remote.Config{}, agent.ErrDenied
	}
	return c, nil
}
