package main

import (
	"testing"

	"collie/internal/repair"
)

func TestReviewRequiresGates(t *testing.T) {
	t.Setenv("COLLIE_REPAIR_MODE", "review")
	t.Setenv("DATABASE_URL", "")
	if err := run(); err != repair.ErrStopped {
		t.Fatal(err)
	}
}
