// Package worker wires the native sources of one workspace.
package worker

import (
	"encoding/json"
	"io"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"strings"

	"collie/internal/integration/jira"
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
	raw, e := io.ReadAll(f)
	if e != nil || !jira.UnambiguousJSON(raw) {
		return source.Hidden
	}
	return decodeExact(raw, out)
}

// readAttempt already checks uniqueness throughout Value and hashes the
// original bytes. Require canonical field names even for a lone alias.
func (a *attempt) UnmarshalJSON(raw []byte) error {
	type request attempt
	return decodeExact(raw, (*request)(a))
}

// Worker documents use exported Go names, including promoted Route fields.
// Check names before encoding/json can match them case-insensitively.
func decodeExact(raw []byte, out any) error {
	var doc any
	if json.Unmarshal(raw, &doc) != nil || !exactFields(doc, reflect.TypeOf(out).Elem()) || json.Unmarshal(raw, out) != nil {
		return source.Hidden
	}
	return nil
}

func exactFields(doc any, typ reflect.Type) bool {
	if typ == reflect.TypeFor[json.RawMessage]() {
		return true
	}
	switch v := doc.(type) {
	case []any:
		if typ.Kind() != reflect.Slice {
			return false
		}
		for _, item := range v {
			if !exactFields(item, typ.Elem()) {
				return false
			}
		}
	case map[string]any:
		for name, item := range v {
			switch typ.Kind() {
			case reflect.Struct:
				field, ok := typ.FieldByName(name)
				if !ok || !field.IsExported() || field.Anonymous || !exactFields(item, field.Type) {
					return false
				}
			case reflect.Map:
				if !exactFields(item, typ.Elem()) {
					return false
				}
			default:
				return false
			}
		}
	}
	return true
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
