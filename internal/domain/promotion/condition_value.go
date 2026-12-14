package promotion

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// normalizedValue is a leaf value after validation. Ordering operators on
// number, money and text use nums; everything else uses strs (lower case).
type normalizedValue struct {
	nums []float64
	strs []string
	b    bool
}

var (
	datePattern = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])$`)
	timePattern = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
	weekdays    = map[string]bool{"mon": true, "tue": true, "wed": true, "thu": true, "fri": true, "sat": true, "sun": true}
)

func isListOperator(op Operator) bool { return op == OpIn || op == OpNotIn }

func isOrderingOperator(op Operator) bool {
	switch op {
	case OpGt, OpGte, OpLt, OpLte, OpBetween:
		return true
	}
	return false
}

func usesNumbers(operand Operand, op Operator) bool {
	switch operand {
	case OperandNumber, OperandMoney:
		return true
	case OperandText:
		return isOrderingOperator(op)
	}
	return false
}

// parseConditionValue checks raw against operand and op.
func parseConditionValue(operand Operand, op Operator, raw json.RawMessage) (normalizedValue, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return normalizedValue{}, fmt.Errorf("value is required")
	}
	if operand == OperandBool {
		var b bool
		if err := json.Unmarshal(raw, &b); err != nil {
			return normalizedValue{}, fmt.Errorf("value must be true or false")
		}
		return normalizedValue{b: b}, nil
	}
	var items []json.RawMessage
	switch {
	case isListOperator(op):
		if err := json.Unmarshal(raw, &items); err != nil || len(items) == 0 {
			return normalizedValue{}, fmt.Errorf("value must be a non-empty list")
		}
		if len(items) > 500 {
			return normalizedValue{}, fmt.Errorf("value list has more than 500 entries")
		}
	case op == OpBetween:
		if err := json.Unmarshal(raw, &items); err != nil || len(items) != 2 {
			return normalizedValue{}, fmt.Errorf("value must be a list of two values [from, to]")
		}
	default:
		items = []json.RawMessage{raw}
	}
	var out normalizedValue
	for _, item := range items {
		if usesNumbers(operand, op) {
			n, err := parseNumber(item, operand == OperandMoney)
			if err != nil {
				return normalizedValue{}, err
			}
			out.nums = append(out.nums, n)
			continue
		}
		s, err := parseScalarString(item, operand == OperandText)
		if err != nil {
			return normalizedValue{}, err
		}
		if err := checkStringFormat(operand, s); err != nil {
			return normalizedValue{}, err
		}
		out.strs = append(out.strs, s)
	}
	if op == OpBetween && len(out.nums) == 2 && out.nums[0] > out.nums[1] {
		return normalizedValue{}, fmt.Errorf("between: from must not be greater than to")
	}
	if op == OpBetween && operand == OperandDate && out.strs[0] > out.strs[1] {
		return normalizedValue{}, fmt.Errorf("between: from date must not be after to date")
	}
	return out, nil
}

func parseNumber(raw json.RawMessage, integer bool) (float64, error) {
	var n float64
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, fmt.Errorf("value must be a number")
	}
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, fmt.Errorf("value must be a finite number")
	}
	if integer && (n != math.Trunc(n) || n < 0) {
		return 0, fmt.Errorf("amount must be a whole number of minor units, not negative")
	}
	return n, nil
}

func parseScalarString(raw json.RawMessage, allowNumber bool) (string, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" {
			return "", fmt.Errorf("value must not be empty")
		}
		return s, nil
	}
	if allowNumber {
		var n float64
		if err := json.Unmarshal(raw, &n); err == nil {
			return strconv.FormatFloat(n, 'f', -1, 64), nil
		}
	}
	return "", fmt.Errorf("value must be text")
}

func checkStringFormat(operand Operand, s string) error {
	switch operand {
	case OperandDate:
		if !datePattern.MatchString(s) {
			return fmt.Errorf("date %q must be YYYY-MM-DD", s)
		}
	case OperandTime:
		if !timePattern.MatchString(s) {
			return fmt.Errorf("time %q must be HH:MM", s)
		}
	case OperandWeekday:
		if !weekdays[s] {
			return fmt.Errorf("weekday %q must be one of mon, tue, wed, thu, fri, sat, sun", s)
		}
	case OperandCurrency:
		if len(s) != 3 {
			return fmt.Errorf("currency %q must be a 3-letter code", s)
		}
	}
	return nil
}

// compareValue applies op. Negative operators negate their positive pair, so
// a missing value (nil) never matches eq/in/contains and always matches
// neq/not_in/not_contains.
func compareValue(operand Operand, op Operator, actual interface{}, want normalizedValue) (bool, error) {
	switch op {
	case OpNeq:
		ok, err := compareValue(operand, OpEq, actual, want)
		return !ok, err
	case OpNotIn:
		ok, err := compareValue(operand, OpIn, actual, want)
		return !ok, err
	case OpNotContains:
		ok, err := compareValue(operand, OpContains, actual, want)
		return !ok, err
	}
	if operand == OperandBool {
		b, ok := actual.(bool)
		return ok && b == want.b, nil
	}
	if usesNumbers(operand, op) {
		for _, n := range actualNumbers(actual) {
			if compareNumber(op, n, want.nums) {
				return true, nil
			}
		}
		return false, nil
	}
	for _, s := range actualStrings(actual) {
		if compareString(operand, op, s, want.strs) {
			return true, nil
		}
	}
	return false, nil
}

func compareNumber(op Operator, n float64, want []float64) bool {
	switch op {
	case OpEq:
		return n == want[0]
	case OpGt:
		return n > want[0]
	case OpGte:
		return n >= want[0]
	case OpLt:
		return n < want[0]
	case OpLte:
		return n <= want[0]
	case OpBetween:
		return n >= want[0] && n <= want[1]
	}
	return false
}

func compareString(operand Operand, op Operator, s string, want []string) bool {
	switch op {
	case OpEq:
		return s == want[0]
	case OpContains:
		return strings.Contains(s, want[0])
	case OpIn:
		for _, w := range want {
			if s == w {
				return true
			}
		}
		return false
	case OpGt:
		return s > want[0]
	case OpGte:
		return s >= want[0]
	case OpLt:
		return s < want[0]
	case OpLte:
		return s <= want[0]
	case OpBetween:
		if operand == OperandTime && want[0] > want[1] {
			// Overnight window, e.g. 22:00–06:00.
			return s >= want[0] || s < want[1]
		}
		if operand == OperandTime {
			return s >= want[0] && s < want[1]
		}
		return s >= want[0] && s <= want[1]
	}
	return false
}

func actualStrings(actual interface{}) []string {
	switch v := actual.(type) {
	case nil:
		return nil
	case string:
		return []string{strings.ToLower(strings.TrimSpace(v))}
	case []string:
		out := make([]string, 0, len(v))
		for _, s := range v {
			out = append(out, strings.ToLower(strings.TrimSpace(s)))
		}
		return out
	case []interface{}:
		out := make([]string, 0, len(v))
		for _, e := range v {
			out = append(out, actualStrings(e)...)
		}
		return out
	case bool:
		return []string{strconv.FormatBool(v)}
	}
	if n, ok := toFloat(actual); ok {
		return []string{strconv.FormatFloat(n, 'f', -1, 64)}
	}
	return []string{strings.ToLower(fmt.Sprint(actual))}
}

func actualNumbers(actual interface{}) []float64 {
	switch v := actual.(type) {
	case nil:
		return nil
	case string:
		n, err := strconv.ParseFloat(strings.TrimSpace(strings.Replace(v, ",", ".", 1)), 64)
		if err != nil {
			return nil
		}
		return []float64{n}
	case []string:
		var out []float64
		for _, s := range v {
			out = append(out, actualNumbers(s)...)
		}
		return out
	case []interface{}:
		var out []float64
		for _, e := range v {
			out = append(out, actualNumbers(e)...)
		}
		return out
	}
	if n, ok := toFloat(actual); ok {
		return []float64{n}
	}
	return nil
}

func toFloat(v interface{}) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case float32:
		return float64(n), true
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}
