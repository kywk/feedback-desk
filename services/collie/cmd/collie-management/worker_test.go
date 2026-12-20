package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"collie/internal/cases"
	"collie/internal/resolution"
	"collie/internal/ticket"
	"github.com/google/uuid"
)

func TestSignedSourceResponse(t *testing.T) {
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "source.signed")
	expected := ticket.SourceResponse{Outcome: "help", EventID: "synthetic"}
	raw, err := json.Marshal(expected)
	if err != nil {
		t.Fatal(err)
	}
	write := func(msg []byte, tamper bool) {
		data := append(ed25519.Sign(private, msg), msg...)
		if tamper {
			data[0] ^= 1
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var got ticket.SourceResponse
	write(raw, false)
	if signed(path, pub, &got) != nil || got != expected {
		t.Fatal("signed event")
	}
	write(raw, true)
	if signed(path, pub, &got) == nil {
		t.Fatal("tampered signature")
	}
	write(append([]byte(`{"Outcome":"resolved",`), raw[1:]...), false)
	if signed(path, pub, &got) == nil {
		t.Fatal("duplicate outcome")
	}
}

func TestCaseReclaimCommand(t *testing.T) {
	for _, name := range []string{"COLLIE_ORG_ID", "COLLIE_WORKSPACE_ID", "COLLIE_WORKER_USER"} {
		t.Setenv(name, uuid.NewString())
	}
	for _, args := range [][]string{{"case-reclaim"}, {"case-reclaim", "invalid"}, {"case-reclaim", uuid.NewString(), "actor"}} {
		err := runConfigured(t.Context(), nil, resolution.Config{}, args)
		if err == nil || len(args) == 2 && err != cases.Invalid {
			t.Fatalf("unexpected command result %v: %v", args, err)
		}
	}
}
