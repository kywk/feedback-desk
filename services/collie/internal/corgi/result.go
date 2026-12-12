package corgi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

const (
	HostReference   = "host_reference"
	GatewayVerified = "gateway_verified"
)

var resultRef = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._:/-]{0,511}$")

type verifiedFields map[string]*string

// Reject duplicate fields before hashing. Ordinary map decoding keeps only the last value.
func (f *verifiedFields) UnmarshalJSON(data []byte) error {
	d := json.NewDecoder(bytes.NewReader(data))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return ErrUnreleased
	}
	fields := verifiedFields{}
	for d.More() {
		tok, err := d.Token()
		key, ok := tok.(string)
		var value *string
		if err != nil || !ok || len(fields) == 3 || fields[key] != nil {
			return ErrUnreleased
		}
		if d.Decode(&value) != nil || value == nil {
			return ErrUnreleased
		}
		fields[key] = value
	}
	*f = fields
	return nil
}

type Result struct {
	Ref    string `json:"result_ref"`
	Output string `json:"output"`
	SHA256 string `json:"output_sha256"`
}

// Result always rechecks release for the expected attempt. For host_reference
// only Ref is returned. The evidence store must match the receipt, scope,
// attempt, lease and digest before exposing any private bytes.
func (c *Client) Result(ctx context.Context, ref Ref, expected Attempt) (Result, error) {
	t, err := c.Get(ctx, ref)
	if err != nil {
		return Result{}, err
	}
	if t.Status != "succeeded" || t.PendingReconciliation || !resultRef.MatchString(t.ResultRef) ||
		!identifier.MatchString(expected.ID) || expected.LeaseVersion <= 0 ||
		t.Attempt.ID != expected.ID || t.Attempt.LeaseVersion != expected.LeaseVersion {
		return Result{}, ErrUnreleased
	}
	if ref.Binding.Mode == HostReference {
		return Result{Ref: t.ResultRef}, nil
	}
	var fields verifiedFields
	if err := c.call(ctx, "GET", "/tasks/"+ref.TaskID+"/result", nil, 200, &fields); err != nil {
		return Result{}, err
	}
	if fields["result_ref"] == nil || fields["output"] == nil || fields["output_sha256"] == nil {
		return Result{}, ErrUnreleased
	}
	r := Result{*fields["result_ref"], *fields["output"], *fields["output_sha256"]}
	if r.Ref != t.ResultRef || len(r.Output) > 32768 || strings.ContainsRune(r.Output, 0) ||
		r.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(r.Output))) {
		return Result{}, ErrUnreleased
	}
	return r, nil
}
