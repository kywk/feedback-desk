// Package worker wires the native sources of one workspace.
package worker

import (
	"encoding/json"
	"io"
	"net/url"
	"os"
	"regexp"
	"strings"

	"collie/internal/source"
	"collie/internal/source/native"
	"github.com/google/uuid"
)

type Delegate struct {
	User, CredentialFile string
}

type Config struct {
	native.Route
	Grant, Connection, Instance, SecretRef, ServiceActor string
	Epoch                                                int64
	Mode, Ingress, VerifyFile, ReceiverOrigin, PullFile  string
	ProbeIssue, EvidenceFile                             string
	DoneStatuses                                         []string
	Delegates                                            map[string]Delegate
}

// Evidence is independently provisioned, never obtained from inbound requests.
type Evidence struct {
	Editors  map[string]string
	Approved map[string]string
	Writes   map[string]string
}

func private(path string) (*os.File, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, source.Hidden
	}
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		f.Close()
		return nil, source.Hidden
	}
	return f, nil
}
func decode(path string, out any) error {
	f, e := private(path)
	if e != nil {
		return e
	}
	defer f.Close()
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	if d.Decode(out) != nil || d.Decode(new(any)) != io.EOF {
		return source.Hidden
	}
	return nil
}
func secret(path string) (string, error) {
	f, e := private(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, 16385))
	v := strings.TrimSuffix(string(raw), "\n")
	if e != nil || len(raw) > 16384 || strings.TrimSpace(v) == "" || strings.ContainsAny(v, "\r\n\x00") {
		return "", source.Hidden
	}
	return v, nil
}

func validID(id string) bool {
	u, e := uuid.Parse(id)
	return e == nil && u != uuid.Nil && id == u.String()
}

var number = regexp.MustCompile("^[1-9][0-9]*$")

func (c Config) valid(user string) bool {
	for _, id := range []string{c.Grant, c.Connection, c.SecretRef, c.Binding, user} {
		if !validID(id) {
			return false
		}
	}
	if c.Instance == "" || c.Epoch < 1 || c.ServiceActor == "" || c.Delegates[c.ServiceActor].User != user || c.Provider == "jira" && !number.MatchString(c.ProbeIssue) || c.Provider == "gitlab" && (!number.MatchString(c.ServiceActor) || c.ProbeIssue != "") {
		return false
	}
	for actor, d := range c.Delegates {
		if actor == "" || !validID(d.User) || d.CredentialFile == "" {
			return false
		}
	}
	if c.Mode == "poll" {
		return c.Ingress == "" && c.VerifySecretRef == "" && c.VerifyFile == "" && c.PullFile == "" && c.ReceiverOrigin == ""
	}
	if c.Mode != "hybrid" && c.Mode != "webhook" || !validID(c.VerifySecretRef) || c.VerifySecretRef == c.SecretRef {
		return false
	}
	if c.Ingress == "direct" {
		return c.VerifyFile != "" && c.PullFile == "" && c.ReceiverOrigin == ""
	}
	u, e := url.Parse(c.ReceiverOrigin)
	return c.Ingress == "receiver" && c.VerifyFile == "" && c.PullFile != "" && e == nil && u.Hostname() != "" && c.ReceiverOrigin == "https://"+u.Host
}
