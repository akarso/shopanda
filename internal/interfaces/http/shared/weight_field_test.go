package shared

import (
	"encoding/json"
	"testing"
)

func TestWeightField(t *testing.T) {
	type body struct {
		Weight WeightField `json:"weight"`
	}
	cases := []struct {
		in      string
		set     bool
		grams   int64
		cleared bool
		bad     bool
	}{
		{in: `{}`},
		{in: `{"weight":null}`, set: true, cleared: true},
		{in: `{"weight":""}`, set: true, cleared: true},
		{in: `{"weight":"1,25"}`, set: true, grams: 1250},
		{in: `{"weight":1.25}`, set: true, grams: 1250},
		{in: `{"weight":0}`, set: true, grams: 0},
		{in: `{"weight":-1}`, bad: true},
		{in: `{"weight":"x"}`, bad: true},
		{in: `{"weight":0.0001}`, bad: true},
		{in: `{"weight":true}`, bad: true},
	}
	for _, c := range cases {
		var b body
		err := json.Unmarshal([]byte(c.in), &b)
		if c.bad {
			if err == nil {
				t.Errorf("%s: want error", c.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.in, err)
			continue
		}
		if b.Weight.Set != c.set {
			t.Errorf("%s: Set = %v", c.in, b.Weight.Set)
		}
		if c.cleared || !c.set {
			if b.Weight.Grams != nil {
				t.Errorf("%s: Grams = %d, want nil", c.in, *b.Weight.Grams)
			}
			continue
		}
		if b.Weight.Grams == nil || *b.Weight.Grams != c.grams {
			t.Errorf("%s: Grams = %v, want %d", c.in, b.Weight.Grams, c.grams)
		}
	}
}
