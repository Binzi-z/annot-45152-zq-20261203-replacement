package combo

import (
	"testing"

	"example.com/feedback/task-45152/internal/model"
)

func TestNormalizeFillsMissingFlagsFalse(t *testing.T) {
	flags := []string{"f1", "f2"}
	cb := model.NormalizeCombo(flags, model.Combo{"f1": true})
	if !cb["f1"] || cb["f2"] {
		t.Fatalf("normalized = %v, want f1=true f2=false", cb)
	}
	if Key(flags, cb) != "f1=true,f2=false" {
		t.Fatalf("key = %q", Key(flags, cb))
	}
}

func TestAllAssignmentsCountAndOrder(t *testing.T) {
	flags := []string{"a", "b"}
	got := AllAssignments(flags)
	if len(got) != 4 {
		t.Fatalf("got %d assignments want 4", len(got))
	}
	wantKeys := []string{"a=false,b=false", "a=true,b=false", "a=false,b=true", "a=true,b=true"}
	for i, cb := range got {
		if k := Key(flags, cb); k != wantKeys[i] {
			t.Errorf("assignment %d key = %q want %q", i, k, wantKeys[i])
		}
	}
}

func TestExpandExplicitPreservesDeclaration(t *testing.T) {
	c := &model.Case{
		Flags:   []string{"f1"},
		Allowed: []model.Combo{{"f1": true}, {"f1": false}},
	}
	got, err := Expand(c)
	if err != nil || len(got) != 2 {
		t.Fatalf("Expand = %v, %v", got, err)
	}
	if Key(c.Flags, got[0]) != "f1=true" {
		t.Fatalf("declaration order not preserved: %s", Key(c.Flags, got[0]))
	}
}

func TestExpandAllCombinationsGuardsCap(t *testing.T) {
	flags := make([]string, 13)
	for i := range flags {
		flags[i] = "f" + string(rune('a'+i))
	}
	c := &model.Case{Flags: flags, AllCombinations: true}
	if _, err := Expand(c); err == nil {
		t.Fatal("13-flag all_combinations must error beyond cap 12")
	}
}
