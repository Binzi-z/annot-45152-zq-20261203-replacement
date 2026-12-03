package mapping

import (
	"encoding/json"
	"testing"

	"example.com/feedback/task-45152/internal/model"
)

func recWith() model.Record {
	return model.Record{
		"log":     model.Record{"event": "login", "event_id": "e1"},
		"user":    model.Record{"name": "Ada", "tier": "gold"},
		"m":       model.Record{"a": model.Record{"x": 1}, "b": model.Record{"y": 2}},
		"missing": nil,
	}
}

func TestResolvePathNamedRoot(t *testing.T) {
	rec := recWith()
	exists, v := ResolvePath(rec, "log.event")
	if !exists || v != "login" {
		t.Fatalf("log.event = %v,%v", exists, v)
	}
	exists, _ = ResolvePath(rec, "user.absent.deep")
	if exists {
		t.Fatal("expected missing intermediate path")
	}
	exists, v = ResolvePath(rec, "missing")
	if !exists || v != nil {
		t.Fatalf("explicit null should be present with nil value, got %v,%v", exists, v)
	}
}

func TestRenameProjection(t *testing.T) {
	cl := Claim{Output: "event", Sources: []model.Source{{Path: "log.event"}}}
	got := EvalClaim(cl, model.Combo{}, recWith())
	if !got.Present || got.Value != "login" || got.Reason != ReasonSourceValue {
		t.Fatalf("rename eval = %+v", got)
	}
}

func TestNestedDefaultFillsAbsent(t *testing.T) {
	raw, _ := json.Marshal("standard")
	cl := Claim{Output: "user.tier", Default: raw, Sources: []model.Source{{Path: "user.tier"}}}
	rec := model.Record{"user": model.Record{"name": "Grace"}}
	got := EvalClaim(cl, model.Combo{}, rec)
	if !got.Present || got.Value != "standard" || !got.UsedDef {
		t.Fatalf("default eval = %+v", got)
	}
	// When the source exists it wins over the default.
	got = EvalClaim(cl, model.Combo{}, recWith())
	if !got.Present || got.Value != "gold" || got.UsedDef {
		t.Fatalf("source should win: %+v", got)
	}
}

func TestConditionalProjection(t *testing.T) {
	when := &model.Condition{All: []model.CondTerm{{Flag: "f_pii", Op: "true"}}}
	cl := Claim{Output: "user.ssn", When: when, Sources: []model.Source{{Path: "user.ssn"}}}
	rec := model.Record{"user": model.Record{"ssn": "123"}}
	on := EvalClaim(cl, model.Combo{"f_pii": true}, rec)
	if !on.Active || !on.Present || on.Value != "123" {
		t.Fatalf("guard-on eval = %+v", on)
	}
	off := EvalClaim(cl, model.Combo{"f_pii": false}, rec)
	if off.Active || off.Present || off.Reason != ReasonGuardFalse {
		t.Fatalf("guard-off eval = %+v want inactive guard_false", off)
	}
}

func TestDeepMergeObjects(t *testing.T) {
	// Numeric literals use float64 to mirror values decoded from JSON records.
	frags := []any{
		map[string]any{"a": map[string]any{"x": float64(1)}, "keep": "k"},
		map[string]any{"a": map[string]any{"y": float64(2)}, "b": float64(3)},
	}
	got := MergeValues("deep", frags).(map[string]any)
	a := got["a"].(map[string]any)
	if a["x"] != float64(1) || a["y"] != float64(2) {
		t.Fatalf("deep merge nested = %v", got["a"])
	}
	if got["keep"] != "k" || got["b"] != float64(3) {
		t.Fatalf("deep merge top-level = %v", got)
	}
	// Inputs must not be mutated.
	if _, ok := frags[0].(map[string]any)["b"]; ok {
		t.Fatal("source fragment mutated by merge")
	}
	// replace strategy takes the last fragment wholesale.
	rep := MergeValues("replace", frags).(map[string]any)
	if _, ok := rep["keep"]; ok {
		t.Fatal("replace should not deep-merge")
	}
	// first strategy keeps the first present value.
	first := MergeValues("first", []any{"a", "b"})
	if first != "a" {
		t.Fatalf("first = %v", first)
	}
}

func TestMissingEvidenceReasons(t *testing.T) {
	rec := model.Record{"other": 1}
	noMapping := EvalClaim(Claim{Output: "x"}, model.Combo{}, rec)
	if noMapping.Reason != ReasonMappingMissing || noMapping.Present {
		t.Fatalf("no-mapping = %+v", noMapping)
	}
	external := EvalClaim(Claim{Output: "e", Sources: []model.Source{{Feed: "audit-feed"}}}, model.Combo{}, rec)
	if external.Reason != ReasonExternalOnly || external.Present {
		t.Fatalf("external-only = %+v", external)
	}
	unresolved := EvalClaim(Claim{Output: "u", Sources: []model.Source{{Path: "nope.path"}}}, model.Combo{}, rec)
	if unresolved.Reason != ReasonSourceUnresolved || unresolved.Present {
		t.Fatalf("unresolved = %+v", unresolved)
	}
}

func TestConditionPathEquality(t *testing.T) {
	cond := &model.Condition{All: []model.CondTerm{{Path: "kind", Op: "eq", Value: json.RawMessage(`"event"`)}}}
	rec := model.Record{"kind": "event"}
	if !EvalCondition(cond, model.Combo{}, rec) {
		t.Fatal("path eq should hold")
	}
	rec2 := model.Record{"kind": "other"}
	if EvalCondition(cond, model.Combo{}, rec2) {
		t.Fatal("path eq should fail")
	}
}

func TestCompileExpandsDefAndInheritsPolicy(t *testing.T) {
	c := &model.Case{
		Flags: []string{"f1"},
		Defs: map[string]*model.Def{
			"d1": {ID: "d1", Merge: "deep", Fields: []*model.Entry{
				{ID: "f1", Output: "leaf", Required: true, Retention: model.TierWarm,
					Sources: []model.Source{{Path: "a.b"}}},
			}},
		},
		Contracts: map[string]*model.Contract{"v1": {Version: "1.0", Entries: []*model.Entry{
			{ID: "root", Output: "root", UseDef: "d1", Protected: true, MaxRetention: model.TierCold},
		}}},
	}
	comp := Compile(c)
	if len(comp.Claims) != 1 {
		t.Fatalf("claims = %d want 1", len(comp.Claims))
	}
	cl := comp.Claims[0]
	if cl.Output != "root.leaf" || cl.DefID != "d1" || cl.Merge != "deep" {
		t.Fatalf("expanded claim = %+v", cl)
	}
	if !cl.Protected || !cl.HasCap || cl.MaxRetention != model.TierCold {
		t.Fatalf("policy inheritance failed: %+v", cl)
	}
	if len(cl.Provenance) != 1 || cl.Provenance[0].Path != "a.b" || cl.Provenance[0].DefID != "d1" {
		t.Fatalf("provenance = %+v", cl.Provenance)
	}
}
