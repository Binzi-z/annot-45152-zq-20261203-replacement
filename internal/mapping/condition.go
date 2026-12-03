package mapping

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"example.com/feedback/task-45152/internal/model"
)

// EvalCondition evaluates a finite predicate against one normalized combo and
// one synthetic record. A nil condition is always active.
func EvalCondition(cond *model.Condition, combo model.Combo, rec model.Record) bool {
	if cond == nil {
		return true
	}
	if len(cond.All) > 0 {
		for _, t := range cond.All {
			if !evalTerm(t, combo, rec) {
				return false
			}
		}
	}
	if len(cond.Any) > 0 {
		ok := false
		for _, t := range cond.Any {
			if evalTerm(t, combo, rec) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if cond.Not != nil && EvalCondition(cond.Not, combo, rec) {
		return false
	}
	return true
}

func evalTerm(t model.CondTerm, combo model.Combo, rec model.Record) bool {
	if t.Flag != "" {
		v := combo[t.Flag] // combos are normalised; missing => false
		switch t.Op {
		case "false":
			return !v
		case "eq":
			return flagValue(t.Value) == v
		case "ne":
			return flagValue(t.Value) != v
		default: // "", "true"
			return v
		}
	}
	// Path atom.
	exists, got := ResolvePath(rec, t.Path)
	switch t.Op {
	case "exists":
		return exists
	case "missing":
		return !exists
	case "eq":
		return exists && EqualJSON(t.Value, got)
	case "ne":
		return !exists || !EqualJSON(t.Value, got)
	default: // "" defaults to existence for path terms
		return exists
	}
}

// flagValue decodes a boolean term value, defaulting to true for a bare
// flag predicate with an explicit true-looking value.
func flagValue(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return true
	}
	var b bool
	if err := json.Unmarshal(raw, &b); err == nil {
		return b
	}
	return true
}

// ConditionHash is a stable content hash used as a graph node key component.
func ConditionHash(cond *model.Condition) string {
	if cond == nil {
		return "always"
	}
	b, _ := json.Marshal(cond)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}
