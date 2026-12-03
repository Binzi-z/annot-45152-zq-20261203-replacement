package review

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"example.com/feedback/task-45152/internal/model"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(wd, "..", "..")
}

func loadCase(t *testing.T, rel string) *model.Case {
	t.Helper()
	c, err := model.LoadPath(filepath.Join(repoRoot(t), rel))
	if err != nil {
		t.Fatalf("load %s: %v", rel, err)
	}
	return c
}

func goldenBytes(t *testing.T, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), rel))
	if err != nil {
		t.Fatalf("read golden %s: %v", rel, err)
	}
	return b
}

var expectedVerdict = map[string]model.Verdict{
	"basic":                    model.VerdictCompliant,
	"divergence":               model.VerdictCompliant,
	"inconsistent-deprecation": model.VerdictInconsistent,
	"inconsistent-combo":       model.VerdictInconsistent,
	"violation":                model.VerdictNonCompliant,
	"missing-evidence":         model.VerdictMissingEvidence,
	"tiny-all":                 model.VerdictCompliant,
	"scale":                    model.VerdictCompliant,
}

func TestFixtureVerdicts(t *testing.T) {
	for name, want := range expectedVerdict {
		c := loadCase(t, filepath.Join("testdata", "cases", name, "case.json"))
		rep := Analyze(c)
		if rep.Verdict != want {
			t.Errorf("%s: verdict = %q want %q (rule errors: %+v)", name, rep.Verdict, want, rep.RuleErrors)
		}
	}
}

// TestGoldenReports reproduces every checked-in golden report byte-for-byte.
// The goldens are the recomputable acceptance artifact: same deterministic
// input + same code path must yield identical JSON including the hash.
func TestGoldenReports(t *testing.T) {
	for name := range expectedVerdict {
		c := loadCase(t, filepath.Join("testdata", "cases", name, "case.json"))
		rep := AnalyzeWith(c, "auto")
		got, err := Encode(rep)
		if err != nil {
			t.Fatalf("%s encode: %v", name, err)
		}
		want := goldenBytes(t, filepath.Join("testdata", "cases", name, "report.golden.json"))
		if string(got) != string(want) {
			t.Errorf("%s: report differs from golden (run the CLI with --out to regenerate)", name)
		}
	}
}

func TestBruteAndSharedAgreeOnAllValidCases(t *testing.T) {
	for name, want := range expectedVerdict {
		if want == model.VerdictInconsistent {
			continue
		}
		c := loadCase(t, filepath.Join("testdata", "cases", name, "case.json"))
		brute := AnalyzeWith(c, "brute")
		shared := AnalyzeWith(c, "shared")
		bm := checkStatusMap(brute.Checks)
		sm := checkStatusMap(shared.Checks)
		if len(bm) != len(sm) {
			t.Errorf("%s: check count brute=%d shared=%d", name, len(bm), len(sm))
		}
		for id, st := range bm {
			if sm[id] != st {
				t.Errorf("%s: check %s brute=%s shared=%s", name, id, st, sm[id])
			}
		}
		// The built-in crosscheck inside each analysis must also agree.
		if brute.Proof.Crosscheck == nil || !brute.Proof.Crosscheck.Agree {
			t.Errorf("%s: brute crosscheck not agreed: %+v", name, brute.Proof.Crosscheck)
		}
		if shared.Proof.Crosscheck == nil || !shared.Proof.Crosscheck.Agree {
			t.Errorf("%s: shared crosscheck not agreed: %+v", name, shared.Proof.Crosscheck)
		}
	}
}

func TestBasicEquivalenceProof(t *testing.T) {
	c := loadCase(t, "testdata/cases/basic/case.json")
	rep := Analyze(c)
	if rep.Equivalence == nil || !rep.Equivalence.Equivalent {
		t.Fatalf("basic must be equivalent: %+v", rep.Equivalence)
	}
	if rep.Equivalence.ComparedEntries != 9 || rep.Equivalence.DivergentEntries != 0 {
		t.Fatalf("equiv counts = compared %d divergent %d", rep.Equivalence.ComparedEntries, rep.Equivalence.DivergentEntries)
	}
	if rep.Equivalence.SignatureHash == "" {
		t.Fatal("missing equivalence signature hash")
	}
	// Deterministic across runs.
	rep2 := Analyze(c)
	if rep2.Equivalence.SignatureHash != rep.Equivalence.SignatureHash || rep2.Hash != rep.Hash {
		t.Fatal("report hash not deterministic across analyses")
	}
	// Brute mode on the small case must independently expand all six combos.
	if rep.Proof.Mode != "brute" || len(rep.Proof.ComboExpansions) != 6 {
		t.Fatalf("basic should use brute expansion of 6 combos, mode=%s expansions=%d",
			rep.Proof.Mode, len(rep.Proof.ComboExpansions))
	}
}

func TestDivergenceFirstEntryAndScope(t *testing.T) {
	c := loadCase(t, "testdata/cases/divergence/case.json")
	rep := AnalyzeWith(c, "shared")
	eq := rep.Equivalence
	if eq == nil || eq.Equivalent {
		t.Fatalf("divergence case must not be equivalent: %+v", eq)
	}
	if eq.DivergentEntries != 2 {
		t.Fatalf("divergent entries = %d want 2", eq.DivergentEntries)
	}
	first := eq.FirstDivergence
	if first == nil || first.EntryID != "evt-trace" || first.Kind != "provenance" || first.Component != "provenance" {
		t.Fatalf("first divergence = %+v", first)
	}
	if first.Output != "trace.eventId" {
		t.Fatalf("first divergence output = %q", first.Output)
	}
	scope := eq.ReleaseScope
	if scope == nil {
		t.Fatal("missing release scope")
	}
	if len(scope.AffectedReleaseIDs) != 1 || scope.AffectedReleaseIDs[0] != "rel-2026-09" {
		t.Fatalf("affected releases = %v want [rel-2026-09]", scope.AffectedReleaseIDs)
	}
	if len(scope.ReleasesA) != 1 || scope.ReleasesA[0].ID != "rel-2026-01" {
		t.Fatalf("releases A = %+v", scope.ReleasesA)
	}
	// The divergence golden must reproduce byte-for-byte from the shared path.
	b, _ := json.MarshalIndent(eq, "", "  ")
	b = append(b, '\n')
	want := goldenBytes(t, "testdata/cases/divergence/equiv.golden.json")
	if string(b) != string(want) {
		t.Error("equiv report differs from equiv.golden.json")
	}
	// Compliance itself still holds on both versions (divergence is a contract
	// equivalence finding, not a configuration compliance failure).
	if rep.Verdict != model.VerdictCompliant {
		t.Fatalf("divergence case compliance verdict = %s want compliant", rep.Verdict)
	}
}

func TestViolationWitnessesAndRetention(t *testing.T) {
	c := loadCase(t, "testdata/cases/violation/case.json")
	rep := Analyze(c)
	if rep.Verdict != model.VerdictNonCompliant {
		t.Fatalf("verdict = %s want non_compliant", rep.Verdict)
	}
	var token, ssn *Check
	for i := range rep.Checks {
		switch rep.Checks[i].ID {
		case "required:v1/crit-token/crit.token":
			token = &rep.Checks[i]
		case "protected_retention:v1/ssn-bad-tier/pii.ssn":
			ssn = &rep.Checks[i]
		}
	}
	if token == nil || token.Status != StatusViolation || token.CounterexampleTotal != 6 {
		t.Fatalf("token check = %+v", token)
	}
	// 4 guard-inactive witnesses (f_extra=false x 4 records) plus 2 missing-path.
	guard, unresolved := 0, 0
	for _, ce := range token.Counterexamples {
		switch ce.Reason {
		case "condition_guard_false":
			guard++
		case "source_path_unresolved":
			unresolved++
		}
	}
	if guard != 4 || unresolved != 2 {
		t.Fatalf("witness reasons guard=%d unresolved=%d", guard, unresolved)
	}
	if ssn == nil || ssn.Status != StatusViolation {
		t.Fatalf("ssn check = %+v", ssn)
	}
	if ssn.Evidence.OutputRank != 4 || ssn.Evidence.CapRank != 3 || ssn.Evidence.EffectiveCap != "cold" {
		t.Fatalf("retention evidence = %+v", ssn.Evidence)
	}
}

func TestMissingEvidenceClass(t *testing.T) {
	c := loadCase(t, "testdata/cases/missing-evidence/case.json")
	rep := Analyze(c)
	if rep.Verdict != model.VerdictMissingEvidence {
		t.Fatalf("verdict = %s want missing_evidence", rep.Verdict)
	}
	statuses := checkStatusMap(rep.Checks)
	if statuses["required:v1/legacy-note/legacy.note"] != StatusUnknown {
		t.Errorf("legacy-note status = %s", statuses["required:v1/legacy-note/legacy.note"])
	}
	if statuses["required:v1/external-rating/ext.rating"] != StatusUnknown {
		t.Errorf("external-rating status = %s", statuses["required:v1/external-rating/ext.rating"])
	}
	if statuses["required:v1/solid/solid"] != StatusHold {
		t.Errorf("solid status = %s", statuses["required:v1/solid/solid"])
	}
}

func TestSeedSampleIsMissingEvidence(t *testing.T) {
	c := loadCase(t, filepath.Join("task", "sample.json"))
	rep := Analyze(c)
	if rep.Verdict != model.VerdictMissingEvidence {
		t.Fatalf("seed verdict = %s want missing_evidence", rep.Verdict)
	}
	m := checkStatusMap(rep.Checks)
	if m["required:seed/event/event"] != StatusUnknown {
		t.Fatalf("seed event check = %v", m)
	}
}

// TestScaleDeltaMetric locks the recomputable node-delta acceptance number for
// deleting one direct entry declaration from the scale case.
func TestScaleDeltaMetric(t *testing.T) {
	c := loadCase(t, "testdata/cases/scale/case.json")
	dr, err := ComputeDelta(c, "entry:direct-07")
	if err != nil {
		t.Fatal(err)
	}
	if dr.BaselineNodes != 15194 || dr.MutatedNodes != 14785 {
		t.Errorf("node totals baseline=%d mutated=%d", dr.BaselineNodes, dr.MutatedNodes)
	}
	if dr.FingerprintChanged != 2 || dr.RemovedNodes != 409 || dr.AddedNodes != 0 {
		t.Errorf("delta counts changed=%d removed=%d added=%d",
			dr.FingerprintChanged, dr.RemovedNodes, dr.AddedNodes)
	}
	if dr.ChangedProofNodes != 411 {
		t.Errorf("ChangedProofNodes = %d want 411", dr.ChangedProofNodes)
	}
	if dr.Target.Ref != "entry:v1:direct-07" {
		t.Errorf("target ref = %q", dr.Target.Ref)
	}
	// Golden delta reproduces byte-for-byte.
	b, _ := json.MarshalIndent(dr, "", "  ")
	b = append(b, '\n')
	want := goldenBytes(t, "testdata/cases/scale/delta.golden.json")
	if string(b) != string(want) {
		t.Error("delta report differs from delta.golden.json")
	}
	// Deterministic recomputation.
	dr2, err := ComputeDelta(c, "entry:direct-07")
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := json.Marshal(dr2)
	b1, _ := json.Marshal(dr)
	if string(b1) != string(b2) {
		t.Fatal("delta not deterministic")
	}
	// The original case must not have been mutated by the delta.
	rep := Analyze(c)
	if rep.Summary.Claims != 28 || len(rep.Checks) == 0 {
		t.Fatalf("original case mutated by delta: claims=%d checks=%d", rep.Summary.Claims, len(rep.Checks))
	}
}

func TestDeltaRejectsUnknownTarget(t *testing.T) {
	c := loadCase(t, "testdata/cases/tiny-all/case.json")
	if _, err := ComputeDelta(c, "bogus:thing"); err == nil {
		t.Fatal("expected error for malformed target")
	}
	if _, err := ComputeDelta(c, "entry:does-not-exist"); err == nil {
		t.Fatal("expected error for missing entry")
	}
}

func TestTinyAllExpandsFourCombos(t *testing.T) {
	c := loadCase(t, "testdata/cases/tiny-all/case.json")
	rep := AnalyzeWith(c, "brute")
	if rep.Summary.LegalCombinations != 4 {
		t.Fatalf("legal combos = %d want 4", rep.Summary.LegalCombinations)
	}
	if len(rep.Proof.ComboExpansions) != 4 {
		t.Fatalf("combo expansions = %d want 4", len(rep.Proof.ComboExpansions))
	}
	if rep.Verdict != model.VerdictCompliant {
		t.Fatalf("tiny-all verdict = %s", rep.Verdict)
	}
}
