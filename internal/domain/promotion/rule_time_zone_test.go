package promotion_test

import (
	"context"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/promotion"
)

func TestRuleTree_DateAndTimeUseLocation(t *testing.T) {
	warsaw, err := time.LoadLocation("Europe/Warsaw")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	cases := []struct {
		name     string
		tree     string
		location *time.Location
		want     bool
	}{
		{"date in shop zone", `{"type":"combine","conditions":[{"type":"date","operator":"eq","value":"2026-12-13"}]}`, warsaw, true},
		{"weekday in shop zone", `{"type":"combine","conditions":[{"type":"weekday","operator":"in","value":["sun"]}]}`, warsaw, true},
		{"time in shop zone", `{"type":"combine","conditions":[{"type":"time_of_day","operator":"between","value":["00:00","01:00"]}]}`, warsaw, true},
		{"no location is UTC", `{"type":"combine","conditions":[{"type":"date","operator":"eq","value":"2026-12-12"}]}`, nil, true},
		{"no location weekday is UTC", `{"type":"combine","conditions":[{"type":"weekday","operator":"in","value":["sun"]}]}`, nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			n, err := promotion.ParseConditions([]byte(tc.tree), promotion.NewEvaluatorRegistry())
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			rc := ruleCart(t) // Saturday 2026-12-12 23:30 UTC = Sunday 00:30 in Warsaw.
			rc.Location = tc.location
			got, err := n.Eval(context.Background(), rc)
			if err != nil {
				t.Fatalf("eval: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestBuiltinConditions_DateAndTimeLabelsNameShopTimeZone(t *testing.T) {
	want := map[string]string{
		"date":        "Date (store time zone)",
		"weekday":     "Day of the week (store time zone)",
		"time_of_day": "Time of day (store time zone)",
	}
	for _, def := range promotion.NewEvaluatorRegistry().ConditionTypes() {
		if label, ok := want[def.ID]; ok && def.Label != label {
			t.Errorf("%s label = %q, want %q", def.ID, def.Label, label)
		}
	}
}
