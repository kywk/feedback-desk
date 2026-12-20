// Package intake normalizes verified source notifications before persistence.
package intake

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

var (
	ErrInvalid = errors.New("invalid ticket event")
	ErrDenied  = errors.New("unconfirmed source scope or operation")
)

func valid(values ...string) bool {
	for _, s := range values {
		if strings.TrimSpace(s) == "" || strings.ContainsRune(s, 0) || !utf8.ValidString(s) {
			return false
		}
	}
	return true
}

type Channel string

const (
	Push Channel = "push"
	Poll Channel = "poll"
)

func digest(v any) string {
	b, _ := json.Marshal(v) // only fixed string records
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
