package intake_test

import (
	"bytes"
	"os"
	"testing"

	"collie/internal/intake"
)

func TestNotification(t *testing.T) {
	const binding = "01941111-2222-7333-8444-555555555555"
	raw, e := os.ReadFile("../../../../contracts/events/example.json")
	if e != nil {
		t.Fatal(e)
	}
	c, e := intake.Notification(raw, binding)
	if e != nil || c.CommentID != "c1" {
		t.Fatal(e)
	}
	if _, e = intake.Notification(raw, "other"); e != intake.ErrDenied {
		t.Fatal("spoof")
	}
	for _, bad := range [][]byte{bytes.Replace(raw, []byte("comment.created"), []byte("ticket.created"), 1), bytes.Replace(raw, []byte("{"), []byte(`{"event_id":"fake",`), 1), append(raw, '0')} {
		if _, e = intake.Notification(bad, binding); e == nil {
			t.Fatal("invalid notification")
		}
	}
}
