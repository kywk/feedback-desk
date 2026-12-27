package main

import "testing"

func TestRetentionSchedule(t *testing.T) {
	const ws = "01912345-6789-7000-8000-123456789abc"
	if s, err := parseRetention("", ""); s != nil || err != nil {
		t.Fatal("must default off")
	}
	for _, pair := range [][2]string{{ws, ""}, {"", "session"}, {"bad", "session"}, {ws, " "}} {
		if s, err := parseRetention(pair[0], pair[1]); s != nil || err == nil {
			t.Fatal("invalid configuration accepted")
		}
	}
	if s, err := parseRetention(ws, "session"); err != nil || s.workspace != ws || s.file != "session" {
		t.Fatal("configuration refused")
	}
}
