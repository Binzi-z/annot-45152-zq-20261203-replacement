package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func rootPath(t *testing.T, rel string) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(wd, "..", "..", rel)
}

func runCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errBuf bytes.Buffer
	code := run(args, &out, &errBuf)
	return code, out.String(), errBuf.String()
}

func TestCLICheckExitCodes(t *testing.T) {
	cases := map[string]int{
		"basic":                    0,
		"divergence":               0,
		"inconsistent-deprecation": 2,
		"inconsistent-combo":       2,
		"violation":                1,
		"missing-evidence":         3,
		"tiny-all":                 0,
		"scale":                    0,
	}
	for name, wantCode := range cases {
		p := rootPath(t, filepath.Join("testdata", "cases", name, "case.json"))
		code, stdout, stderr := runCLI(t, "check", p)
		if code != wantCode {
			t.Errorf("%s: exit=%d want %d (stderr: %s)", name, code, wantCode, stderr)
			continue
		}
		var rep struct {
			Verdict string `json:"verdict"`
		}
		if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
			t.Errorf("%s: stdout not JSON: %v\n%s", name, err, stdout[:min(200, len(stdout))])
			continue
		}
		if rep.Verdict == "" {
			t.Errorf("%s: empty verdict", name)
		}
	}
}

func TestCLISeedSampleFrozenPrompt(t *testing.T) {
	p := rootPath(t, filepath.Join("task", "sample.json"))
	code, stdout, stderr := runCLI(t, "check", p)
	if code != 3 {
		t.Fatalf("seed exit=%d want 3; stderr=%s", code, stderr)
	}
	var rep struct {
		Verdict string `json:"verdict"`
		Checks  []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Reason string `json:"reason"`
		} `json:"checks"`
	}
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Verdict != "missing_evidence" {
		t.Fatalf("seed verdict=%s want missing_evidence", rep.Verdict)
	}
	if len(rep.Checks) != 1 || rep.Checks[0].Status != "unknown" || rep.Checks[0].Reason != "mapping_missing" {
		t.Fatalf("seed checks = %+v", rep.Checks)
	}
}

func TestCLIEquivCommands(t *testing.T) {
	div := rootPath(t, "testdata/cases/divergence/case.json")
	code, stdout, stderr := runCLI(t, "equiv", div)
	if code != 1 {
		t.Fatalf("divergence equiv exit=%d want 1; stderr=%s", code, stderr)
	}
	var eq struct {
		Equivalent      bool   `json:"equivalent"`
		FirstEntry      string `json:"-"`
		FirstDivergence struct {
			EntryID string `json:"entry_id"`
			Kind    string `json:"kind"`
		} `json:"first_divergence"`
		Scope struct {
			Affected []string `json:"affected_release_ids"`
		} `json:"release_scope"`
	}
	if err := json.Unmarshal([]byte(stdout), &eq); err != nil {
		t.Fatal(err)
	}
	if eq.Equivalent || eq.FirstDivergence.EntryID != "evt-trace" || eq.FirstDivergence.Kind != "provenance" {
		t.Fatalf("divergence equiv = %+v", eq)
	}
	if len(eq.Scope.Affected) != 1 || eq.Scope.Affected[0] != "rel-2026-09" {
		t.Fatalf("scope = %+v", eq.Scope.Affected)
	}

	basic := rootPath(t, "testdata/cases/basic/case.json")
	code, stdout, _ = runCLI(t, "equiv", basic)
	if code != 0 {
		t.Fatalf("basic equiv exit=%d want 0", code)
	}
	var ok struct {
		Equivalent bool `json:"equivalent"`
	}
	if err := json.Unmarshal([]byte(stdout), &ok); err != nil {
		t.Fatal(err)
	}
	if !ok.Equivalent {
		t.Fatal("basic should be equivalent")
	}
}

func TestCLIDeltaCommand(t *testing.T) {
	p := rootPath(t, "testdata/cases/scale/case.json")
	code, stdout, stderr := runCLI(t, "delta", p, "--target", "entry:direct-07")
	if code != 0 {
		t.Fatalf("delta exit=%d; stderr=%s", code, stderr)
	}
	var dr struct {
		ChangedProofNodes  int `json:"changed_proof_nodes"`
		FingerprintChanged int `json:"fingerprint_changed"`
		RemovedNodes       int `json:"removed_nodes"`
	}
	if err := json.Unmarshal([]byte(stdout), &dr); err != nil {
		t.Fatal(err)
	}
	if dr.ChangedProofNodes != 411 || dr.FingerprintChanged != 2 || dr.RemovedNodes != 409 {
		t.Fatalf("delta metric = %+v want 411/2/409", dr)
	}
}

func TestCLISchemaAndHelpAndErrors(t *testing.T) {
	code, stdout, _ := runCLI(t, "schema", "case")
	if code != 0 || !strings.Contains(stdout, "logreview.case/v1") || !strings.Contains(stdout, "$defs") {
		t.Fatalf("schema command code=%d stdout head=%s", code, stdout[:min(120, len(stdout))])
	}
	code, stdout, _ = runCLI(t, "--help")
	if code != 0 || !strings.Contains(stdout, "logreview check") {
		t.Fatalf("help code=%d", code)
	}
	code, _, stderr := runCLI(t, "check", "does-not-exist/case.json")
	if code != 2 || !strings.Contains(stderr, "stat") {
		t.Fatalf("bad path code=%d stderr=%s", code, stderr)
	}
	code, _, _ = runCLI(t, "frobnicate")
	if code != 2 {
		t.Fatalf("unknown command exit=%d want 2", code)
	}
	code, _, stderr = runCLI(t, "delta", rootPath(t, "testdata/cases/tiny-all/case.json"))
	if code != 2 || !strings.Contains(stderr, "--target") {
		t.Fatalf("delta without target code=%d stderr=%s", code, stderr)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
