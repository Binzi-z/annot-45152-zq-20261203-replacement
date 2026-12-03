package model

import (
	"os"
	"path/filepath"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	// Tests run with cwd = internal/model; repository root is two levels up.
	return filepath.Join(wd, "..", "..")
}

func TestLoadAllFixturesValidate(t *testing.T) {
	root := repoRoot(t)
	cases := []string{
		"basic", "divergence", "violation", "missing-evidence", "tiny-all", "scale",
	}
	for _, name := range cases {
		p := filepath.Join(root, "testdata", "cases", name, "case.json")
		c, err := LoadPath(p)
		if err != nil {
			t.Errorf("%s: LoadPath: %v", name, err)
			continue
		}
		if errs := c.Validate(); len(errs) != 0 {
			for _, e := range errs {
				t.Errorf("%s: unexpected rule error %s: %s (%s)", name, e.Code, e.Message, e.Ref)
			}
		}
	}
}

func TestInconsistentDeprecationFixture(t *testing.T) {
	root := repoRoot(t)
	c, err := LoadPath(filepath.Join(root, "testdata", "cases", "inconsistent-deprecation", "case.json"))
	if err != nil {
		t.Fatal(err)
	}
	errs := c.Validate()
	if len(errs) != 1 || errs[0].Code != "DEPRECATION_MOVED_EARLIER" {
		t.Fatalf("want exactly DEPRECATION_MOVED_EARLIER, got %+v", errs)
	}
}

func TestInconsistentComboFixtureCodes(t *testing.T) {
	root := repoRoot(t)
	c, err := LoadPath(filepath.Join(root, "testdata", "cases", "inconsistent-combo", "case.json"))
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]int{}
	for _, e := range c.Validate() {
		codes[e.Code]++
	}
	for _, want := range []string{"UNKNOWN_FLAG_IN_COMBO", "DUPLICATE_COMBO", "UNKNOWN_FLAG_IN_CONDITION"} {
		if codes[want] == 0 {
			t.Errorf("expected rule error %s in %v", want, codes)
		}
	}
}

func TestSeedSampleAdapter(t *testing.T) {
	root := repoRoot(t)
	c, err := LoadPath(filepath.Join(root, "task", "sample.json"))
	if err != nil {
		t.Fatalf("seed must load: %v", err)
	}
	if len(c.Flags) != 2 || c.Flags[0] != "f1" || c.Flags[1] != "f2" {
		t.Fatalf("seed flags = %v", c.Flags)
	}
	if len(c.Allowed) != 1 {
		t.Fatalf("seed allowed = %v", c.Allowed)
	}
	if c.Contracts["seed"] == nil || len(c.Contracts["seed"].Entries) != 2 {
		t.Fatalf("seed entries should be event(required) + internal_note(retention), got %+v", c.Contracts["seed"])
	}
	var event *Entry
	var note *Entry
	for _, e := range c.Contracts["seed"].Entries {
		switch e.ID {
		case "event":
			event = e
		case "internal_note":
			note = e
		}
	}
	if event == nil || !event.Required {
		t.Fatalf("event entry = %+v", event)
	}
	if note == nil || note.Retention != TierArchive {
		t.Fatalf("internal_note entry = %+v", note)
	}
	if c.Defs["summary-v2"] == nil || c.Defs["summary-v1"] == nil {
		t.Fatalf("alteration defs not adapted: %+v", c.Defs)
	}
	if len(c.Alterations) != 1 || c.Alterations[0].Definition != "summary-v2" || c.Alterations[0].Replaces != "summary-v1" {
		t.Fatalf("alterations = %+v", c.Alterations)
	}
	if errs := c.Validate(); len(errs) != 0 {
		t.Fatalf("adapted seed must validate, got %+v", errs)
	}
}

func TestPathAndTierValidation(t *testing.T) {
	if !ValidPath("a.b_c-1") || ValidPath("a..b") || ValidPath(".a") || ValidPath("a.b!") {
		t.Fatal("ValidPath behaviour mismatch")
	}
	if !ValidTier(TierArchive) || ValidTier("purple") {
		t.Fatal("ValidTier behaviour mismatch")
	}
	if !ValidDate("2026-12-04") || ValidDate("2026-13-01") || ValidDate("2026-12-4") {
		t.Fatal("ValidDate behaviour mismatch")
	}
}
