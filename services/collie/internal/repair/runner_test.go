package repair

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestSharedDeadline(t *testing.T) {
	first := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ minutes, remaining, want int }{{60, 90, 30}, {12, 90, 12}, {60, 8, 8}} {
		g := group{Minutes: tc.minutes, Mode: "autonomous_repair"}
		end := deadline(first, g, first.Add(time.Duration(tc.remaining)*time.Minute))
		if end.Sub(first) != time.Duration(tc.want)*time.Minute {
			t.Fatal(end)
		}
	}
}

func TestSupervisorEvidence(t *testing.T) {
	ctx := context.Background()
	r := Request{Version: "1", AttemptID: id(), Number: 3, BaseCommit: strings.Repeat("a", 40), AllowedPaths: []string{"src/a"}, PatchDigest: hash([]byte("patch")), Checks: []string{"unit"}, Network: "none"}
	f := fixture{objects: [][2]string{{}, {}, {id(), id()}}}
	o, _ := f.Run(ctx, r)
	p, _ := f.Inspect(ctx, Execution{Request: r})
	if !verify(r, o, p) {
		t.Fatal("valid proof rejected")
	}
	for name, change := range map[string]func(*Output, *Proof){
		"original":           func(_ *Output, p *Proof) { p.OriginalIntact = false },
		"side effect":        func(_ *Output, p *Proof) { p.NoSideEffects = false },
		"weakened":           func(_ *Output, p *Proof) { p.ChecksIntact = false },
		"missing check":      func(o *Output, p *Proof) { o.PassedChecks = []string{}; p.Passed = o.PassedChecks },
		"scope":              func(o *Output, p *Proof) { o.ChangedPaths = []string{"src/b"}; p.Changed = o.ChangedPaths },
		"late":               func(o *Output, _ *Proof) { o.AttemptID = id() },
		"tamper":             func(_ *Output, p *Proof) { p.Report = []byte("altered") },
		"cleanup":            func(o *Output, _ *Proof) { o.Reclaimed = false },
		"wrong base":         func(_ *Output, p *Proof) { p.Base = strings.Repeat("b", 40) },
		"not a test failure": func(o *Output, _ *Proof) { o.Status = "failed" },
	} {
		t.Run(name, func(t *testing.T) {
			out, proof := o, p
			change(&out, &proof)
			if verify(r, out, proof) {
				t.Fatal("accepted")
			}
		})
	}
	for _, bad := range []string{"../a", "a/../../b", ".git/config", "x/.GIT/index", "/abs", "a\\b", "./a"} {
		if paths([]string{bad}) {
			t.Fatal(bad)
		}
	}
}
