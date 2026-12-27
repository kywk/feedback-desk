package knowledge

import "testing"

func TestReview(t *testing.T) {
	v := Version{Revision: 1, State: "candidate", Body: "original"}
	for _, action := range []string{"expired", "close", "edit", "auto_confirm"} {
		if _, ok := v.Review(action, ""); ok {
			t.Fatal(action)
		}
	}
	confirmed, ok := v.Review("confirm", "")
	if !ok || confirmed.State != "confirmed" || confirmed.Revision != 2 {
		t.Fatal(confirmed)
	}
	edited, ok := confirmed.Review("edit", "replacement")
	if !ok || edited.State != "candidate" || edited.Revision != 3 || edited.Body != "replacement" || confirmed.Body != "original" {
		t.Fatal(edited)
	}
	rejected, ok := edited.Review("reject", "")
	if !ok || rejected.State != "rejected" {
		t.Fatal(rejected)
	}
	if _, ok := rejected.Review("confirm", ""); ok {
		t.Fatal("rejected version published")
	}
}

func TestEverySourceRequired(t *testing.T) {
	v := Version{Sources: []string{"a", "b"}}
	allowed := map[string]bool{"a": true, "b": true}
	read := func(ref string) bool { return allowed[ref] }
	if !v.Visible(read) {
		t.Fatal("valid references hidden")
	}
	delete(allowed, "b")
	if v.Visible(read) || (Version{}).Visible(read) {
		t.Fatal("missing grant")
	}
}
