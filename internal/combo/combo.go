// Package combo expands and canonicalises the declared legal enablement
// combinations. Small cases enumerate every legal combination independently;
// the shared proof representation keys nodes by the canonical combo key.
package combo

import (
	"fmt"

	"example.com/feedback/task-45152/internal/model"
)

// Expand returns the deterministic list of legal combinations as complete
// assignments. For explicit "allowed" declarations the order is the declared
// order (normalised); for "all_combinations" it is the canonical binary
// enumeration over flags in declaration order.
func Expand(c *model.Case) ([]model.Combo, error) {
	if c.AllCombinations {
		if len(c.Flags) > model.MaxAllCombinations {
			return nil, fmt.Errorf("all_combinations over %d flags exceeds cap %d", len(c.Flags), model.MaxAllCombinations)
		}
		return AllAssignments(c.Flags), nil
	}
	out := make([]model.Combo, 0, len(c.Allowed))
	for _, cb := range c.Allowed {
		out = append(out, model.NormalizeCombo(c.Flags, cb))
	}
	return out, nil
}

// AllAssignments enumerates all 2^n assignments. Flag j (in declaration
// order) takes bit j of the index; the sequence is deterministic.
func AllAssignments(flags []string) []model.Combo {
	n := len(flags)
	total := 1 << n
	out := make([]model.Combo, 0, total)
	for i := 0; i < total; i++ {
		cb := make(model.Combo, n)
		for j, f := range flags {
			cb[f] = uint(i>>j)&1 == 1
		}
		out = append(out, cb)
	}
	return out
}

// Key is the canonical key of a normalised combo.
func Key(flags []string, cb model.Combo) string {
	return model.ComboKey(flags, model.NormalizeCombo(flags, cb))
}
