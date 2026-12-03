package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// LoadPath loads a case from a JSON file or a directory containing case.json.
// It accepts both the rich logreview.case/v1 document and the compact public
// seed shape shipped at task/sample.json (contract/flags/allowed/alteration).
func LoadPath(path string) (*Case, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", path, err)
	}
	if st.IsDir() {
		path = filepath.Join(path, "case.json")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	c, err := ParseCase(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if c.Name == "" {
		base := filepath.Base(path)
		c.Name = stringsTrimSuffix(base, ".json")
	}
	c.sourcePath = path
	return c, nil
}

// SourcePath records where the case was loaded from (used by the CLI report).
func (c *Case) SourcePath() string { return c.sourcePath }

// ParseCase decodes a case document, auto-detecting the compact seed shape.
func ParseCase(data []byte) (*Case, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("empty document")
	}
	var probe struct {
		Schema   string          `json:"schema"`
		Contract json.RawMessage `json:"contract"`
	}
	if err := json.Unmarshal(trimmed, &probe); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	if probe.Schema == "" && len(probe.Contract) > 0 {
		return parseSeed(trimmed)
	}
	var c Case
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("decode case: %w", err)
	}
	if c.Schema == "" {
		c.Schema = CaseSchema
	}
	return &c, nil
}

// seedFile mirrors task/sample.json: a single flat contract with required
// fields and a field->tier retention map, explicit allowed combos and an
// alteration naming a definition replacement.
type seedFile struct {
	Contract *struct {
		Required  []string          `json:"required"`
		Retention map[string]string `json:"retention"`
	} `json:"contract"`
	Flags       []string     `json:"flags"`
	Allowed     []Combo      `json:"allowed"`
	Alteration  *Alteration  `json:"alteration"`
	Alterations []Alteration `json:"alterations"`
}

func parseSeed(data []byte) (*Case, error) {
	var s seedFile
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("decode seed shape: %w", err)
	}
	c := &Case{
		Schema:        CaseSchema,
		Name:          "seed",
		Flags:         s.Flags,
		Allowed:       s.Allowed,
		ContractOrder: []string{"seed"},
		Contracts:     map[string]*Contract{"seed": {Version: "seed"}},
		Defs:          map[string]*Def{},
	}
	ct := c.Contracts["seed"]
	seen := map[string]bool{}
	for _, name := range s.Contract.Required {
		if name == "" {
			continue
		}
		ct.Entries = append(ct.Entries, &Entry{ID: name, Output: name, Required: true})
		seen[name] = true
	}
	tiers := make([]string, 0, len(s.Contract.Retention))
	for name := range s.Contract.Retention {
		tiers = append(tiers, name)
	}
	sort.Strings(tiers)
	for _, name := range tiers {
		tier := Tier(s.Contract.Retention[name])
		if seen[name] {
			for _, e := range ct.Entries {
				if e.ID == name || e.Output == name {
					e.Retention = tier
				}
			}
			continue
		}
		ct.Entries = append(ct.Entries, &Entry{ID: name, Output: name, Retention: tier})
	}
	alts := s.Alterations
	if s.Alteration != nil {
		alts = append([]Alteration{*s.Alteration}, alts...)
	}
	for _, a := range alts {
		c.Alterations = append(c.Alterations, a)
		if a.Definition != "" {
			if _, ok := c.Defs[a.Definition]; !ok {
				c.Defs[a.Definition] = &Def{ID: a.Definition, Replaces: a.Replaces}
			}
		}
		if a.Replaces != "" {
			if _, ok := c.Defs[a.Replaces]; !ok {
				c.Defs[a.Replaces] = &Def{ID: a.Replaces}
			}
		}
	}
	return c, nil
}

func stringsTrimSuffix(s, suffix string) string {
	if len(s) >= len(suffix) && s[len(s)-len(suffix):] == suffix {
		return s[:len(s)-len(suffix)]
	}
	return s
}
