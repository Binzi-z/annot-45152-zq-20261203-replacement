package retention

import (
	"testing"

	"example.com/feedback/task-45152/internal/model"
)

func TestLatticeOrder(t *testing.T) {
	want := []model.Tier{model.TierEphemeral, model.TierHot, model.TierWarm, model.TierCold, model.TierArchive}
	for i, tier := range want {
		r, ok := Rank(tier)
		if !ok || r != i {
			t.Fatalf("Rank(%q) = %d,%v want %d", tier, r, ok, i)
		}
	}
}

func TestAllowed(t *testing.T) {
	cases := []struct {
		out, cap model.Tier
		want     bool
	}{
		{model.TierCold, model.TierCold, true},     // at the designated layer
		{model.TierHot, model.TierCold, true},      // stricter than cap
		{model.TierArchive, model.TierCold, false}, // exceeds cap
		{model.TierArchive, model.TierArchive, true},
		{model.TierWarm, model.TierEphemeral, false},
	}
	for _, tc := range cases {
		got, err := Allowed(tc.out, tc.cap)
		if err != nil {
			t.Fatalf("Allowed(%s,%s): %v", tc.out, tc.cap, err)
		}
		if got != tc.want {
			t.Errorf("Allowed(%s,%s) = %v want %v", tc.out, tc.cap, got, tc.want)
		}
	}
}

func TestTightest(t *testing.T) {
	// Smallest rank = strictest / shortest retention layer.
	got, ok := Tightest(model.TierArchive, model.TierCold, model.TierWarm)
	if !ok || got != model.TierWarm {
		t.Fatalf("Tightest(archive,cold,warm) = %q,%v want warm", got, ok)
	}
	got, ok = Tightest(model.TierArchive, model.TierCold)
	if !ok || got != model.TierCold {
		t.Fatalf("Tightest(archive,cold) = %q,%v want cold", got, ok)
	}
	got, ok = Tightest(model.TierCold, model.TierCold)
	if !ok || got != model.TierCold {
		t.Fatalf("Tightest(cold,cold) = %q,%v want cold", got, ok)
	}
	if _, ok := Tightest("nope"); ok {
		t.Fatal("unknown tier should be ignored -> not found")
	}
}
