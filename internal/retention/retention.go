// Package retention implements the finite retention-layer lattice used by
// protected-field checks and contract equivalence.
package retention

import (
	"fmt"

	"example.com/feedback/task-45152/internal/model"
)

// ranks orders layers by retention reach: a larger rank means the data may be
// kept longer / farther from the source. A protected field may not land on a
// layer whose rank exceeds its designated cap.
var ranks = map[model.Tier]int{
	model.TierEphemeral: 0,
	model.TierHot:       1,
	model.TierWarm:      2,
	model.TierCold:      3,
	model.TierArchive:   4,
}

// Order is the canonical low-to-high layer order.
var Order = []model.Tier{
	model.TierEphemeral,
	model.TierHot,
	model.TierWarm,
	model.TierCold,
	model.TierArchive,
}

// Rank returns the lattice rank of a tier.
func Rank(t model.Tier) (int, bool) {
	r, ok := ranks[t]
	return r, ok
}

// MustRank panics on an unknown tier; callers validate first.
func MustRank(t model.Tier) int {
	return ranks[t]
}

// Compare returns -1 if a is stricter (shorter retention) than b, 0 if
// equal, +1 if a is looser. Unknown tiers error.
func Compare(a, b model.Tier) (int, error) {
	ra, oka := ranks[a]
	rb, okb := ranks[b]
	if !oka {
		return 0, fmt.Errorf("unknown retention tier %q", a)
	}
	if !okb {
		return 0, fmt.Errorf("unknown retention tier %q", b)
	}
	switch {
	case ra < rb:
		return -1, nil
	case ra > rb:
		return 1, nil
	default:
		return 0, nil
	}
}

// Allowed reports whether the declared output tier stays within the cap
// (output may be at the cap layer or any stricter layer).
func Allowed(output, capTier model.Tier) (bool, error) {
	c, err := Compare(output, capTier)
	if err != nil {
		return false, err
	}
	return c <= 0, nil
}

// Tightest returns the most restrictive (smallest rank) tier among the given
// tiers. It is used to combine source classification caps with an entry cap.
func Tightest(tiers ...model.Tier) (model.Tier, bool) {
	var best model.Tier
	bestRank := 1 << 30
	found := false
	for _, t := range tiers {
		r, ok := ranks[t]
		if !ok {
			continue
		}
		if r < bestRank {
			bestRank = r
			best = t
			found = true
		}
	}
	return best, found
}

// Name returns the canonical string name.
func Name(t model.Tier) string { return string(t) }
