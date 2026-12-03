package model

import (
	"fmt"
	"sort"
	"strings"
)

// NormalizeCombo returns a complete assignment over flags: flags absent from
// the declared combo default to false (a declared enabled-set may be partial).
// The returned map is a fresh copy.
func NormalizeCombo(flags []string, c Combo) Combo {
	out := make(Combo, len(flags))
	for _, f := range flags {
		v, ok := c[f]
		out[f] = ok && v
	}
	return out
}

// ComboKey is the canonical deterministic key for a normalized assignment,
// independent of JSON map iteration order.
func ComboKey(flags []string, c Combo) string {
	parts := make([]string, 0, len(flags))
	for _, f := range flags {
		v := false
		if c != nil {
			v = c[f]
		}
		parts = append(parts, fmt.Sprintf("%s=%t", f, v))
	}
	return strings.Join(parts, ",")
}

// SortedComboKeys returns canonical keys sorted lexicographically (used for
// deterministic witness ordering).
func SortedComboKeys(flags []string, combos []Combo) []string {
	keys := make([]string, 0, len(combos))
	for _, c := range combos {
		keys = append(keys, ComboKey(flags, NormalizeCombo(flags, c)))
	}
	sort.Strings(keys)
	return keys
}

// ValidPath reports whether a dotted selector is a finite sequence of
// non-empty segments made of letters, digits, underscore, dash and star.
func ValidPath(p string) bool {
	if p == "" {
		return false
	}
	for _, seg := range strings.Split(p, ".") {
		if seg == "" {
			return false
		}
		for _, r := range seg {
			switch {
			case r >= 'a' && r <= 'z':
			case r >= 'A' && r <= 'Z':
			case r >= '0' && r <= '9':
			case r == '_' || r == '-' || r == '*':
			default:
				return false
			}
		}
	}
	return true
}

// ValidTier reports whether t is one of the finite retention layers.
func ValidTier(t Tier) bool {
	switch t {
	case TierEphemeral, TierHot, TierWarm, TierCold, TierArchive:
		return true
	}
	return false
}

// ValidDate reports whether s is an ISO calendar date YYYY-MM-DD.
func ValidDate(s string) bool {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return false
	}
	for i, ch := range s {
		if i == 4 || i == 7 {
			continue
		}
		if ch < '0' || ch > '9' {
			return false
		}
	}
	// time.Parse would also reject impossible dates; keep the check local so
	// the model package has no time dependency in validation ordering.
	m := int(s[5]-'0')*10 + int(s[6]-'0')
	d := int(s[8]-'0')*10 + int(s[9]-'0')
	if m < 1 || m > 12 || d < 1 || d > 31 {
		return false
	}
	return true
}

// DateLess reports whether a < b as ISO dates (callers validate first).
func DateLess(a, b string) bool { return a < b }
