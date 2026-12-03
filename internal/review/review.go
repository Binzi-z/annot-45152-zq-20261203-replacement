// Package review implements the offline configuration reviewer: it expands
// declared legal combinations, evaluates the versioned mapping syntax over
// the deterministic synthetic configuration sets, classifies every obligation
// as hold / violation / unknown, and builds either an independent brute-force
// expansion (small cases) or a memoised shared proof graph (scale inputs).
package review

import (
	"fmt"
	"sort"

	"example.com/feedback/task-45152/internal/combo"
	"example.com/feedback/task-45152/internal/mapping"
	"example.com/feedback/task-45152/internal/model"
	"example.com/feedback/task-45152/internal/proof"
)

// AutoBruteThreshold is the maximum conceptual claim evaluation count for
// which the independent brute-force expander is selected. Above it the shared
// proof representation is used. Both modes are always cross-checked in tests.
const AutoBruteThreshold = 6000

// RecRef is one record with its owning config set and a stable record id.
type RecRef struct {
	SetID    string
	RecordID string
	Record   model.Record
	Index    int
}

// Outcome is one claim x combo x record evaluation, normalised for check
// aggregation and mode-independent comparison.
type Outcome struct {
	ComboKey string
	Combo    model.Combo
	SetID    string
	RecordID string
	Reason   string
	Active   bool
	Present  bool
}

// Analyze runs the review with automatic mode selection.
func Analyze(c *model.Case) *Report { return AnalyzeWith(c, "auto") }

// AnalyzeWith runs the review in the given mode: "auto", "brute" or "shared".
func AnalyzeWith(c *model.Case, mode string) *Report {
	r, _ := analyze(c, mode, true)
	return r
}

// analyze runs the review and optionally returns the shared graph (when the
// primary mode is shared) so the delta engine can snapshot it.
func analyze(c *model.Case, mode string, crosscheck bool) (*Report, *proof.Graph) {
	r := &Report{
		Tool:     "logreview",
		Schema:   model.ReportSchema,
		CaseName: c.Name,
	}
	r.Checks = []Check{}

	errs := c.Validate()
	if len(errs) > 0 {
		r.Verdict = model.VerdictInconsistent
		r.RuleErrors = errs
		r.Summary = Summary{
			Contracts: len(c.Contracts), Flags: len(c.Flags),
			ConfigSets: len(c.ConfigSets),
		}
		r.Proof = baseProof(c)
		r.FinalizeHash()
		return r, nil
	}

	combos, err := combo.Expand(c)
	if err != nil {
		r.Verdict = model.VerdictInconsistent
		r.RuleErrors = []model.RuleError{{Code: "COMBO_EXPAND_FAILED", Message: err.Error()}}
		r.FinalizeHash()
		return r, nil
	}
	recs := flattenRecords(c)
	comp := mapping.Compile(c)

	requestedMode := mode
	if mode != "brute" && mode != "shared" {
		mode = "auto"
	}
	if mode == "auto" {
		naive := len(comp.Claims) * len(combos) * len(recs)
		if naive <= AutoBruteThreshold {
			mode = "brute"
		} else {
			mode = "shared"
		}
	}

	var g *proof.Graph
	var checks []Check
	var stats *ProofStats
	if mode == "brute" {
		checks, stats = runBrute(comp, combos, recs)
		if crosscheck {
			otherChecks, _ := runShared(comp, combos, recs, nil)
			stats.Crosscheck = buildCrosscheck("shared", checks, otherChecks)
		}
	} else {
		g = proof.New()
		checks, stats = runShared(comp, combos, recs, g)
		if crosscheck {
			otherChecks, _ := runBrute(comp, combos, recs)
			stats.Crosscheck = buildCrosscheck("brute", checks, otherChecks)
		}
	}
	stats.AutoSelected = requestedMode == "auto"
	r.Checks = checks
	r.Proof = stats

	// Equivalence of the two ordered contract versions (registers equiv nodes
	// into the shared graph when present).
	if eq := CompareVersions(c, comp, g); eq != nil {
		r.Equivalence = eq
	}
	if g != nil {
		stats.GraphNodes = g.Len()
		stats.MemoHits = g.Hits()
	}

	r.Summary = buildSummary(c, combos, recs, comp, checks)
	r.Verdict = aggregateVerdict(checks)
	r.FinalizeHash()
	return r, g
}

func flattenRecords(c *model.Case) []RecRef {
	var out []RecRef
	for _, cs := range c.ConfigSets {
		for i, rec := range cs.Records {
			rid := recordID(rec, i)
			out = append(out, RecRef{SetID: cs.ID, RecordID: rid, Record: rec, Index: i})
		}
	}
	return out
}

func recordID(rec model.Record, i int) string {
	if rec != nil {
		if v, ok := rec["id"]; ok {
			if s, ok := v.(string); ok && s != "" {
				return s
			}
		}
	}
	return fmt.Sprintf("record-%03d", i+1)
}

func baseProof(c *model.Case) *ProofStats {
	return &ProofStats{Mode: "none", LegalCombinations: 0, ConfigRecords: countRecords(c)}
}

func countRecords(c *model.Case) int {
	n := 0
	for _, cs := range c.ConfigSets {
		n += len(cs.Records)
	}
	return n
}

// ---- brute force: independent expansion of every legal combo -----------

func runBrute(comp *mapping.Compiled, combos []model.Combo, recs []RecRef) ([]Check, *ProofStats) {
	outcomes := map[string][]Outcome{}
	stats := &ProofStats{Mode: "brute", LegalCombinations: len(combos),
		ConfigRecords: len(recs), Claims: len(comp.Claims)}
	comboSteps := map[string]int{}
	comboEvals := map[string]int{}
	totalSteps := 0
	for _, cl := range comp.Claims {
		for _, cb := range combos {
			ck := combo.Key(comp.Flags, cb)
			for _, rr := range recs {
				ev := mapping.EvalClaim(cl, cb, rr.Record)
				totalSteps += ev.StepCount()
				comboSteps[ck] += ev.StepCount()
				comboEvals[ck]++
				outcomes[cl.ID] = append(outcomes[cl.ID], Outcome{
					ComboKey: ck, Combo: cb, SetID: rr.SetID, RecordID: rr.RecordID,
					Reason: ev.Reason, Active: ev.Active, Present: ev.Present,
				})
			}
		}
	}
	stats.NaiveClaimEvaluations = len(comp.Claims) * len(combos) * len(recs)
	stats.NaiveSteps = totalSteps
	for _, cb := range combos {
		ck := combo.Key(comp.Flags, cb)
		stats.ComboExpansions = append(stats.ComboExpansions, ComboExpansion{
			ComboKey: ck, Evaluations: comboEvals[ck], Steps: comboSteps[ck],
		})
	}
	sort.Slice(stats.ComboExpansions, func(i, j int) bool {
		return stats.ComboExpansions[i].ComboKey < stats.ComboExpansions[j].ComboKey
	})
	checks := buildChecks(comp, outcomes)
	return checks, stats
}

// ---- shared graph: memoised representation -----------------------------

func runShared(comp *mapping.Compiled, combos []model.Combo, recs []RecRef, g *proof.Graph) ([]Check, *ProofStats) {
	if g == nil {
		g = proof.New()
	}
	flags := comp.Flags
	outcomes := map[string][]Outcome{}
	totalSteps := 0
	for _, cl := range comp.Claims {
		for _, cb := range combos {
			ck := combo.Key(flags, cb)
			for _, rr := range recs {
				recKey := rr.SetID + "/" + rr.RecordID
				// Shared primitive: condition evaluation (same predicate, combo, record).
				condKey := "cond:" + mapping.ConditionHash(cl.When) + ":" + ck + ":" + recKey
				g.Get(condKey, "condition", nil, func() proof.Result {
					active := mapping.EvalCondition(cl.When, cb, rr.Record)
					return proof.Result{Status: StatusHold, Value: map[string]any{"active": active}}
				})
				// Shared primitive: dotted path resolution (same path+record across claims).
				for _, s := range cl.Sources {
					if s.Path == "" {
						continue
					}
					pathKey := "path:" + recKey + ":" + s.Path
					g.Get(pathKey, "path", nil, func() proof.Result {
						exists, v := mapping.ResolvePath(rr.Record, s.Path)
						return proof.Result{Status: StatusHold, Value: map[string]any{"exists": exists, "value": v}}
					})
				}
				// Shared primitive: expansion of a shared-definition field. Two
				// entries referencing the same def field reuse one node.
				defKey := ""
				if cl.DefID != "" {
					defKey = fmt.Sprintf("defeval:%s:%d:%s:%s", cl.DefID, cl.FieldIndex, ck, recKey)
					g.Get(defKey, "defeval", nil, func() proof.Result {
						ev := mapping.EvalClaim(cl, cb, rr.Record)
						return proof.Result{Status: nodeStatus(ev), Reason: ev.Reason,
							Value: map[string]any{"present": ev.Present, "active": ev.Active}}
					})
				}
				ev := mapping.EvalClaim(cl, cb, rr.Record)
				totalSteps += ev.StepCount()
				claimKey := "claim:" + cl.ID + ":" + ck + ":" + recKey
				deps := []string{condKey}
				if defKey != "" {
					deps = append(deps, defKey)
				}
				g.Get(claimKey, "claim", deps, func() proof.Result {
					return proof.Result{Status: nodeStatus(ev), Reason: ev.Reason,
						Value: map[string]any{"present": ev.Present, "active": ev.Active, "reason": ev.Reason}}
				})
				outcomes[cl.ID] = append(outcomes[cl.ID], Outcome{
					ComboKey: ck, Combo: cb, SetID: rr.SetID, RecordID: rr.RecordID,
					Reason: ev.Reason, Active: ev.Active, Present: ev.Present,
				})
			}
		}
	}
	stats := &ProofStats{
		Mode: "shared", LegalCombinations: len(combos), ConfigRecords: len(recs), Claims: len(comp.Claims),
		NaiveClaimEvaluations: len(comp.Claims) * len(combos) * len(recs), NaiveSteps: totalSteps,
		GraphNodes: g.Len(), MemoHits: g.Hits(),
	}
	checks := buildChecks(comp, outcomes)
	registerConclusionNodes(g, comp, checks)
	stats.GraphNodes = g.Len()
	stats.MemoHits = g.Hits()
	return checks, stats
}

func nodeStatus(ev mapping.EvalResult) string {
	if ev.Present {
		return StatusHold
	}
	switch ev.Reason {
	case mapping.ReasonMappingMissing, mapping.ReasonExternalOnly:
		return StatusUnknown
	default:
		return StatusViolation
	}
}
