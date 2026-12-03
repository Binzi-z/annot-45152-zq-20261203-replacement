// Command genfixtures regenerates the deterministic scale synthetic case.
// It uses only index arithmetic (no randomness, no clock) so the checked-in
// testdata/cases/scale/case.json is reproducible byte-for-byte.
//
// Run from the repository root:
//
//	go run ./cmd/genfixtures
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"example.com/feedback/task-45152/internal/model"
)

const outPath = "testdata/cases/scale/case.json"

func main() {
	c := buildScaleCase()
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		panic(err)
	}
	b = append(b, '\n')
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(outPath, b, 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("wrote %s (%d bytes): %d claims-ish entries, %d combos, %d records\n",
		outPath, len(b), len(c.Contracts["v1"].Entries), comboCount(c), recordCount(c))
}

func comboCount(c *model.Case) int { return len(c.Allowed) }
func recordCount(c *model.Case) int {
	n := 0
	for _, s := range c.ConfigSets {
		n += len(s.Records)
	}
	return n
}

func buildScaleCase() *model.Case {
	flags := []string{"f0", "f1", "f2", "f3", "f4"}
	allowed := make([]model.Combo, 0, 16)
	for i := 0; i < 16; i++ {
		cb := model.Combo{}
		for j, f := range flags {
			cb[f] = uint(i>>uint(j))&1 == 1
		}
		allowed = append(allowed, cb)
	}

	sets := []model.ConfigSet{
		{ID: "scale-alpha"},
		{ID: "scale-beta"},
	}
	for k := 0; k < 2; k++ {
		set := &sets[k]
		for i := 0; i < 12; i++ {
			rid := fmt.Sprintf("scale-%s-%02d", map[bool]string{true: "alpha", false: "beta"}[k == 0], i+1)
			rec := model.Record{
				"id":     rid,
				"log":    model.Record{"event": fmt.Sprintf("evt-%02d", i), "event_id": fmt.Sprintf("eid-%d-%02d", k, i)},
				"user":   model.Record{"name": fmt.Sprintf("user-%d-%02d", k, i)},
				"deploy": model.Record{"env": map[bool]string{true: "prod-cn", false: "prod-eu"}[k == 0], "region": fmt.Sprintf("region-%02d", i)},
				"s": model.Record{
					"n1": fmt.Sprintf("n1-%d-%02d", k, i),
					"n3": fmt.Sprintf("n3-%d-%02d", k, i),
				},
				"m": model.Record{
					"objA": model.Record{"side": "A", "idx": i, "set": k},
					"objB": model.Record{"side": "B", "idx": i, "set": k},
					"tag":  fmt.Sprintf("tag-%d-%02d", k, i),
				},
				"c":      model.Record{"c1": fmt.Sprintf("c1-%d-%02d", k, i), "c2": fmt.Sprintf("c2-%d-%02d", k, i), "has": true},
				"direct": model.Record{},
			}
			// Every direct entry source path fields.dXX is present.
			direct := rec["direct"].(model.Record)
			for j := 0; j < 16; j++ {
				direct[fmt.Sprintf("d%02d", j)] = fmt.Sprintf("direct-%d-%02d-%02d", k, i, j)
			}
			// n2 is deterministically missing on every fifth record so the
			// defaulted nested field is exercised at scale.
			if i%5 != 0 {
				s := rec["s"].(model.Record)
				s["n2"] = fmt.Sprintf("n2-%d-%02d", k, i)
			}
			set.Records = append(set.Records, rec)
		}
	}

	defs := map[string]*model.Def{
		"d-nest": {
			ID:    "d-nest",
			Merge: "deep",
			Fields: []*model.Entry{
				{ID: "nest-n1", Output: "n1", Required: true, Retention: "warm",
					Sources: []model.Source{{Path: "s.n1", Retention: "warm"}}},
				{ID: "nest-n2", Output: "n2", Required: true, Retention: "warm", Default: mustJSON(0),
					Sources: []model.Source{{Path: "s.n2", Retention: "warm"}}},
				{ID: "nest-n3", Output: "n3", Required: true, Retention: "warm",
					Sources: []model.Source{{Path: "s.n3", Retention: "warm"}}},
			},
		},
		"d-merge": {
			ID:    "d-merge",
			Merge: "deep",
			Fields: []*model.Entry{
				{ID: "merge-obj", Output: "obj", Retention: "warm", Merge: "deep",
					Sources: []model.Source{{Path: "m.objA"}, {Path: "m.objB"}}},
				{ID: "merge-tag", Output: "tag", Required: true, Retention: "warm", Default: mustJSON("untagged"),
					Sources: []model.Source{{Path: "m.tag", Retention: "warm"}}},
			},
		},
		"d-cond": {
			ID: "d-cond",
			Fields: []*model.Entry{
				{ID: "cond-c1", Output: "c1", Retention: "cold",
					When:    &model.Condition{All: []model.CondTerm{{Flag: "f0", Op: "true"}}},
					Sources: []model.Source{{Path: "c.c1"}}},
				{ID: "cond-c2", Output: "c2", Retention: "cold",
					When: &model.Condition{All: []model.CondTerm{
						{Flag: "f1", Op: "true"},
						{Path: "c.has", Op: "exists"},
					}},
					Sources: []model.Source{{Path: "c.c2"}}},
			},
		},
	}

	entries := []*model.Entry{}
	// 16 direct leaf declarations (the delta target deletes direct-07).
	for j := 0; j < 16; j++ {
		id := fmt.Sprintf("direct-%02d", j)
		entries = append(entries, &model.Entry{
			ID: id, Output: fmt.Sprintf("out.d%02d", j), Required: true, Retention: "hot",
			Sources: []model.Source{{Path: fmt.Sprintf("direct.d%02d", j)}},
		})
	}
	entries = append(entries,
		&model.Entry{ID: "grp-nest-a", Output: "nest-a", UseDef: "d-nest"},
		&model.Entry{ID: "grp-nest-b", Output: "nest-b", UseDef: "d-nest"},
		&model.Entry{ID: "grp-merge-a", Output: "merge-a", UseDef: "d-merge"},
		&model.Entry{ID: "grp-merge-b", Output: "merge-b", UseDef: "d-merge"},
		&model.Entry{ID: "grp-cond", Output: "cond-root", UseDef: "d-cond"},
	)

	c := &model.Case{
		Schema:        model.CaseSchema,
		Name:          "scale-shared-representation",
		Description:   "Scale input: 16 declared combos x 24 records x 28 claims with shared defs; exercises the memoised proof graph and the delete-one-declaration node delta.",
		Flags:         flags,
		Allowed:       allowed,
		ContractOrder: []string{"v1"},
		Contracts:     map[string]*model.Contract{"v1": {Version: "1.0.0", ReleasedAt: "2026-03-01", Entries: entries}},
		Defs:          defs,
		Releases:      []model.Release{{ID: "rel-scale", Contract: "v1", ReleasedAt: "2026-03-10"}},
		ConfigSets:    sets,
	}
	return c
}

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
