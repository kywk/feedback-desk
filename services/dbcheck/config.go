package dbcheck

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
)

// Keep the expected database independent of the connection string. All callers,
// including the standalone verifier, must check the same deployment setting.
func physicalDatabase(service string) (string, error) {
	switch service {
	case "collie", "receiver":
		return service, nil
	case "airedale":
	default:
		return "", errors.New("unknown database")
	}
	path, configured := os.LookupEnv("AIREDALE_DB_CONFIG")
	if !configured {
		return service, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", errors.New("cannot read AIREDALE_DB_CONFIG")
	}
	var cfg struct {
		Database string `json:"database"`
	}
	// As for the manifest, accept whitespace but reject duplicate or extra keys.
	var compact bytes.Buffer
	invalid := errors.New("invalid AIREDALE_DB_CONFIG")
	if json.Compact(&compact, raw) != nil || json.Unmarshal(raw, &cfg) != nil {
		return "", invalid
	}
	expected, err := json.Marshal(cfg)
	name := cfg.Database
	if err != nil || !bytes.Equal(compact.Bytes(), expected) || name == "" ||
		len(name) > 63 || strings.TrimSpace(name) != name || strings.ContainsRune(name, 0) {
		return "", invalid
	}
	return name, nil
}
