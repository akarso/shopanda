package shared

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"

	"github.com/akarso/shopanda/internal/domain/catalog"
)

// WeightField is a JSON "weight" request field in kilograms (PR-1992).
// It accepts a number (1.25), a string with a comma or a dot ("1,25"), or
// null / "" to clear. Set is false when the field was omitted.
type WeightField struct {
	Set   bool
	Grams *int64
}

// UnmarshalJSON implements json.Unmarshaler.
func (w *WeightField) UnmarshalJSON(raw []byte) error {
	w.Set = true
	w.Grams = nil
	raw = bytes.TrimSpace(raw)
	if bytes.Equal(raw, []byte("null")) {
		return nil
	}
	var text string
	if len(raw) > 0 && raw[0] == '"' {
		if err := json.Unmarshal(raw, &text); err != nil {
			return catalog.ErrInvalidWeight
		}
	} else {
		var n float64
		if err := json.Unmarshal(raw, &n); err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return catalog.ErrInvalidWeight
		}
		text = strconv.FormatFloat(n, 'f', -1, 64)
	}
	g, err := catalog.ParseWeightKg(text)
	if err != nil {
		return err
	}
	w.Grams = g
	return nil
}
