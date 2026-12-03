package review

import (
	"fmt"
	"sort"
	"strings"

	"example.com/feedback/task-45152/internal/mapping"
	"example.com/feedback/task-45152/internal/model"
	"example.com/feedback/task-45152/internal/proof"
	"example.com/feedback/task-45152/internal/retention"
)

// buildChecks turns raw outcomes into the deterministic obligation list.
func buildChecks(comp *mapping.Compiled, outcomes map[string][]Outcome) []Check {
	checks := []Check{}
	for _, cl := range comp.Claims {
		if cl.Required {
			checks = append(checks, buildRequiredCheck(cl, outcomes[cl.ID]))
		}
		if cl.Protected {
			checks = append(checks, buildRetentionCheck(cl))
		}
	}
	return checks
}

func buildRequiredCheck(cl mapping.Claim, outs []Outcome) Check {
	c := Check{
		ID:       "required:" + cl.ID,
		Kind:     KindRequiredPersistence,
		Contract: cl.ContractKey,
		Version:  cl.ContractVersion,
		Entry:    cl.EntryID,
		Output:   cl.Output,
	}
	ev := &CheckEvidence{Required: true, Evaluations: len(outs)}
	c.Evidence = ev

	// Rule-level evidence gaps are "missing evidence", not proved absences.
	if len(cl.Sources) == 0 && len(cl.Default) == 0 {
		c.Status = StatusUnknown
		c.Reason = mapping.ReasonMappingMissing
		ev.Absent = len(outs)
		return c
	}
	externalOnly := len(cl.ExternalFeeds) > 0 && len(cl.Sources) == len(cl.ExternalFeeds) && len(cl.Default) == 0
	if externalOnly {
		c.Status = StatusUnknown
		c.Reason = mapping.ReasonExternalOnly
		ev.Absent = len(outs)
		return c
	}

	var witnesses []Counterexample
	present, absent, inactive := 0, 0, 0
	unknownGap := false
	for _, o := range outs {
		if o.Present {
			present++
			continue
		}
		absent++
		if !o.Active {
			inactive++
		}
		switch o.Reason {
		case mapping.ReasonMappingMissing, mapping.ReasonExternalOnly:
			unknownGap = true
		case mapping.ReasonGuardFalse, mapping.ReasonSourceUnresolved:
			witnesses = append(witnesses, Counterexample{
				ComboKey: o.ComboKey, Combo: o.Combo, ConfigSet: o.SetID,
				RecordID: o.RecordID, Output: cl.Output, Reason: o.Reason,
			})
		}
	}
	ev.Present = present
	ev.Absent = absent
	ev.GuardInactive = inactive

	if len(witnesses) > 0 {
		sortCounterexamples(witnesses)
		c.CounterexampleTotal = len(witnesses)
		if len(witnesses) > MaxCounterexamples {
			c.Counterexamples = append([]Counterexample(nil), witnesses[:MaxCounterexamples]...)
		} else {
			c.Counterexamples = witnesses
		}
		c.Status = StatusViolation
		c.Reason = "required_field_not_persisted"
		return c
	}
	if unknownGap {
		c.Status = StatusUnknown
		c.Reason = "required_claim_has_no_resolvable_evidence"
		return c
	}
	c.Status = StatusHold
	c.Reason = "persisted_across_all_legal_combinations"
	return c
}

func buildRetentionCheck(cl mapping.Claim) Check {
	c := Check{
		ID:       "protected_retention:" + cl.ID,
		Kind:     KindProtectedRetention,
		Contract: cl.ContractKey,
		Version:  cl.ContractVersion,
		Entry:    cl.EntryID,
		Output:   cl.Output,
	}
	caps := append([]model.Tier{cl.MaxRetention}, cl.SourceCaps...)
	eff, _ := retention.Tightest(caps...)
	if eff == "" {
		eff = cl.MaxRetention
	}
	outRank, _ := retention.Rank(cl.Retention)
	capRank, _ := retention.Rank(eff)
	ev := &CheckEvidence{
		Protected:    true,
		Retention:    string(cl.Retention),
		Cap:          string(cl.MaxRetention),
		EffectiveCap: string(eff),
		OutputRank:   outRank,
		CapRank:      capRank,
	}
	for _, t := range cl.SourceCaps {
		ev.SourceCaps = append(ev.SourceCaps, string(t))
	}
	c.Evidence = ev

	ok, err := retention.Allowed(cl.Retention, eff)
	if err != nil {
		c.Status = StatusUnknown
		c.Reason = "retention_tier_unresolved: " + err.Error()
		return c
	}
	if ok {
		c.Status = StatusHold
		c.Reason = fmt.Sprintf("retention %s <= designated cap %s", cl.Retention, eff)
		return c
	}
	c.Status = StatusViolation
	c.Reason = fmt.Sprintf("protected field retained at %s which exceeds designated layer %s (source caps %v)",
		cl.Retention, eff, ev.SourceCaps)
	return c
}

func sortCounterexamples(w []Counterexample) {
	sort.Slice(w, func(i, j int) bool {
		if w[i].ComboKey != w[j].ComboKey {
			return w[i].ComboKey < w[j].ComboKey
		}
		if w[i].ConfigSet != w[j].ConfigSet {
			return w[i].ConfigSet < w[j].ConfigSet
		}
		return w[i].RecordID < w[j].RecordID
	})
}

// registerConclusionNodes adds per-check and rollup nodes to the shared graph
// so snapshot diffs count conclusion changes, not only leaf evaluations.
func registerConclusionNodes(g *proof.Graph, comp *mapping.Compiled, checks []Check) {
	byContract := map[string]map[string]string{}
	for i := range checks {
		c := &checks[i]
		key := "check:" + c.ID
		c.NodeKey = key
		cc := c
		g.Get(key, "check", nil, func() proof.Result {
			return proof.Result{Status: cc.Status, Reason: cc.Reason,
				Value: map[string]any{"id": cc.ID, "kind": cc.Kind, "total": cc.CounterexampleTotal}}
		})
		if byContract[c.Contract] == nil {
			byContract[c.Contract] = map[string]string{}
		}
		byContract[c.Contract][c.ID] = c.Status
	}
	for _, cr := range comp.Contracts {
		statuses := byContract[cr.Key]
		key := "rollup:contract:" + cr.Key
		worst := worstStatus(statuses)
		snapshot := map[string]string{}
		for k, v := range statuses {
			snapshot[k] = v
		}
		g.Get(key, "rollup", nil, func() proof.Result {
			return proof.Result{Status: worst, Value: snapshot}
		})
	}
	overall := aggregateVerdict(checks)
	g.Get("rollup:case", "rollup", nil, func() proof.Result {
		return proof.Result{Status: string(overall), Value: map[string]any{
			"checks":    len(checks),
			"hold":      countStatus(checks, StatusHold),
			"violation": countStatus(checks, StatusViolation),
			"unknown":   countStatus(checks, StatusUnknown),
		}}
	})
}

func worstStatus(statuses map[string]string) string {
	worst := StatusHold
	for _, s := range statuses {
		if statusRank(s) > statusRank(worst) {
			worst = s
		}
	}
	return worst
}

func statusRank(s string) int {
	switch s {
	case StatusViolation:
		return 3
	case StatusUnknown:
		return 2
	case StatusHold:
		return 1
	default:
		return 0
	}
}

func countStatus(checks []Check, status string) int {
	n := 0
	for _, c := range checks {
		if c.Status == status {
			n++
		}
	}
	return n
}

func aggregateVerdict(checks []Check) model.Verdict {
	if countStatus(checks, StatusViolation) > 0 {
		return model.VerdictNonCompliant
	}
	if countStatus(checks, StatusUnknown) > 0 {
		return model.VerdictMissingEvidence
	}
	return model.VerdictCompliant
}

func buildSummary(c *model.Case, combos []model.Combo, recs []RecRef, comp *mapping.Compiled, checks []Check) Summary {
	s := Summary{
		Contracts:         len(c.Contracts),
		Flags:             len(c.Flags),
		LegalCombinations: len(combos),
		ConfigSets:        len(c.ConfigSets),
		ConfigRecords:     len(recs),
		Claims:            len(comp.Claims),
		RequiredChecks:    0,
		ProtectedChecks:   0,
		HoldChecks:        countStatus(checks, StatusHold),
		ViolationChecks:   countStatus(checks, StatusViolation),
		UnknownChecks:     countStatus(checks, StatusUnknown),
	}
	for _, ch := range checks {
		switch ch.Kind {
		case KindRequiredPersistence:
			s.RequiredChecks++
		case KindProtectedRetention:
			s.ProtectedChecks++
		}
		s.CounterexampleTotal += ch.CounterexampleTotal
	}
	return s
}

func buildCrosscheck(otherMode string, primary, other []Check) *Crosscheck {
	otherMap := map[string]string{}
	for _, c := range other {
		otherMap[c.ID] = c.Status
	}
	var mismatches []string
	for _, c := range primary {
		if s, ok := otherMap[c.ID]; !ok {
			mismatches = append(mismatches, fmt.Sprintf("%s missing in %s", c.ID, otherMode))
		} else if s != c.Status {
			mismatches = append(mismatches, fmt.Sprintf("%s: %s->%s", c.ID, c.Status, s))
		}
	}
	if len(primary) != len(other) {
		mismatches = append(mismatches, fmt.Sprintf("check count %d vs %d", len(primary), len(other)))
	}
	sort.Strings(mismatches)
	return &Crosscheck{Mode: otherMode, Agree: len(mismatches) == 0, ComparedChecks: len(primary), Mismatches: mismatches}
}

// checkStatusMap is used by tests/CLI helpers.
func checkStatusMap(checks []Check) map[string]string {
	m := map[string]string{}
	for _, c := range checks {
		m[c.ID] = c.Status
	}
	return m
}

// stableJoin joins sorted strings for deterministic messages.
func stableJoin(ss []string) string {
	cp := append([]string(nil), ss...)
	sort.Strings(cp)
	return strings.Join(cp, ",")
}
