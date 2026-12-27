package review

import "testing"

func TestApprovalLimits(t *testing.T) {
	for _, tc := range []struct {
		mode, risk        string
		max               int
		independent, want bool
	}{
		{"observe", "R1", 3, true, false},
		{"collaborative", "R1", 3, true, false},
		{"controlled_repair", "R0", 4, true, false},
		{"controlled_repair", "R1", 1, false, true},
		{"controlled_repair", "R2", 2, false, false},
		{"controlled_repair", "R2", 2, true, true},
		{"autonomous_repair", "R3", 2, true, false},
		{"autonomous_repair", "R4", 4, true, false},
	} {
		p := Plan{Risk: tc.risk, IndependentReview: tc.independent}
		a := policy{Enabled: true, Mode: tc.mode, MaxRisk: tc.max}
		if p.approvable(a) != tc.want {
			t.Errorf("approval limit %+v", tc)
		}
		a.Enabled = false
		if p.approvable(a) {
			t.Fatal("disabled policy")
		}
	}
}
