package main

import (
	"context"
	"testing"

	"collie/internal/resolution"
	v "collie/internal/verification"
	"github.com/google/uuid"
)

func TestVerificationResumeCommand(t *testing.T) {
	for _, name := range []string{"COLLIE_ORG_ID", "COLLIE_WORKSPACE_ID", "COLLIE_WORKER_USER"} {
		t.Setenv(name, uuid.NewString())
	}
	for _, args := range [][]string{{"verification-resume"}, {"verification-resume", "invalid"}, {"verification-resume", uuid.NewString(), "actor"}, {"verification-resume", uuid.NewString()}} {
		err := runConfigured(context.Background(), nil, resolution.Config{}, args)
		if err == nil || len(args) == 2 && err != v.ErrDenied {
			t.Fatalf("expected rejection for %v: %v", args, err)
		}
	}
}
