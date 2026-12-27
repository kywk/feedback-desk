package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestReminderPolicy(t *testing.T) {
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	const day = 24 * time.Hour
	for _, tc := range []struct {
		policy  string
		elapsed time.Duration
		sent    []int32
		want    int
		expire  bool
	}{
		{`{"reminderDays":[3,7],"expireAfterDays":14}`, 3*day - time.Nanosecond, nil, 0, false},
		{`{"reminderDays":[3,7],"expireAfterDays":14}`, 3 * day, nil, 3, false},
		{`{"reminderDays":[3,7],"expireAfterDays":14}`, 6 * day, []int32{3}, 0, false},
		{`{"reminderDays":[3,7],"expireAfterDays":14}`, 7 * day, []int32{3}, 7, false},
		{`{"reminderDays":[3,7],"expireAfterDays":14}`, 14*day - time.Nanosecond, []int32{3, 7}, 0, false},
		{`{"reminderDays":[3,7],"expireAfterDays":14}`, 14 * day, nil, 0, true},
		{`{"reminderDays":[5,2],"expireAfterDays":null}`, 30 * day, nil, 5, false},
		{`{"reminderDays":[5,2],"expireAfterDays":null}`, 30 * day, []int32{5}, 0, false},
		{`{"reminderDays":[],"expireAfterDays":null}`, 30 * day, nil, 0, false},
		{`{"reminderDays":[],"expireAfterDays":2}`, 2 * day, nil, 0, true},
	} {
		input := readObject(json.NewDecoder(strings.NewReader(`{"confirmationPolicy":`+tc.policy+"}")), 0, false)
		fields(input, "confirmationPolicy", "")
		raw, err := json.Marshal(input["confirmationPolicy"])
		if err != nil {
			t.Fatal(err)
		}
		var p confirmationPolicy
		if err = json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		got, expired := p.due(pendingConfirmation{Started: start, Control: "active", Reminded: tc.sent}, start.Add(tc.elapsed))
		if got != tc.want || expired != tc.expire {
			t.Errorf("%s at %s sent %v got (%d,%t)", tc.policy, tc.elapsed, tc.sent, got, expired)
		}
	}
}

func TestReminderExclusions(t *testing.T) {
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	p := confirmationPolicy{ReminderDays: []int{3, 7}, ExpireAfterDays: new(14)}
	for _, r := range []pendingConfirmation{
		{Control: "active"},
		{Started: start, Control: "manual_takeover"},
		{Started: start, Control: "awaiting_human"},
		{Started: start, Control: "paused"},
		{Started: start, Control: "active", Blocked: true},
		{Started: start, Control: "active", Risk: []string{"S1"}},
		{Started: start, Control: "active", Risk: []string{"S2"}},
		{Started: start, Control: "active", Risk: []string{"S3", "Security"}},
		{Started: start, Control: "active", Risk: []string{"data_integrity"}},
	} {
		if d, expire := p.due(r, start.Add(14*24*time.Hour)); d != 0 || expire {
			t.Errorf("excluded %+v got (%d,%t)", r, d, expire)
		}
	}
}
