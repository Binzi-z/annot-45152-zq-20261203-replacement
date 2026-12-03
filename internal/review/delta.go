package review

import (
	"encoding/json"
	"fmt"
	"strings"

	"example.com/feedback/task-45152/internal/model"
	"example.com/feedback/task-45152/internal/proof"
)

// MaxDeltaDiffEntries bounds the embedded per-node diff lists in the CLI
// report; the aggregate counts always cover the whole graph.
const MaxDeltaDiffEntries = 200

// ParseDeltaTarget parses a deletion target:
//
//	entry:<id>            remove entry <id> from the first contract defining it
//	entry:<key>:<id>      remove entry <id> from contract key <key>
//	combo:<canonical-key> remove the declared legal combination with that key
//	combo:#<index>         remove the declared combination at 0-based index
func ParseDeltaTarget(s string) (DeltaTarget, error) {
	switch {
	case strings.HasPrefix(s, "entry:"):
		return DeltaTarget{Kind: "entry", Ref: strings.TrimPrefix(s, "entry:")}, nil
	case strings.HasPrefix(s, "combo:"):
		return DeltaTarget{Kind: "combo", Ref: strings.TrimPrefix(s, "combo:")}, nil
	default:
		return DeltaTarget{}, fmt.Errorf("delta target must be entry:<id>[@contract] or combo:<key>; got %q", s)
	}
}

// ComputeDelta builds the shared proof graph for the baseline case and for a
// deep-copied case with one declaration removed, then diffs node snapshots.
// The headline ChangedProofNodes is the count of nodes whose existence or
// conclusion fingerprint changed (changed + removed + added); the strict
// same-key fingerprint changes are reported separately.
func ComputeDelta(c *model.Case, targetSpec string) (*DeltaReport, error) {
	target, err := ParseDeltaTarget(targetSpec)
	if err != nil {
		return nil, err
	}
	baseReport, baseGraph := analyze(c, "shared", false)
	if baseGraph == nil || baseReport.Verdict == model.VerdictInconsistent {
		codes := []string{}
		for _, e := range baseReport.RuleErrors {
			codes = append(codes, e.Code)
		}
		return nil, fmt.Errorf("baseline case is not analyzable (rule errors: %s)", strings.Join(codes, ","))
	}

	mutated, err := cloneCase(c)
	if err != nil {
		return nil, err
	}
	deletedRef, err := applyDeletion(mutated, target)
	if err != nil {
		return nil, err
	}
	mutReport, mutGraph := analyze(mutated, "shared", false)
	if mutGraph == nil {
		return nil, fmt.Errorf("mutated case produced no proof graph")
	}

	diff := proof.DiffSnapshots(baseGraph.Snapshot(), mutGraph.Snapshot())
	changed, removed, added := diff.Counts()

	dr := &DeltaReport{
		Target:             target,
		BaselineVerdict:    baseReport.Verdict,
		MutatedVerdict:     mutReport.Verdict,
		BaselineNodes:      baseGraph.Len(),
		MutatedNodes:       mutGraph.Len(),
		FingerprintChanged: changed,
		RemovedNodes:       removed,
		AddedNodes:         added,
		ChangedProofNodes:  changed + removed + added,
		Diff:               diff,
	}
	dr.Target.Ref = deletedRef
	if len(diff.Changed) > MaxDeltaDiffEntries || len(diff.Removed) > MaxDeltaDiffEntries || len(diff.Added) > MaxDeltaDiffEntries {
		dr.DetailTruncated = true
		dr.Diff.Changed = truncateEntries(diff.Changed)
		dr.Diff.Removed = truncateEntries(diff.Removed)
		dr.Diff.Added = truncateEntries(diff.Added)
	}
	return dr, nil
}

func truncateEntries(es []proof.DiffEntry) []proof.DiffEntry {
	if len(es) <= MaxDeltaDiffEntries {
		return es
	}
	return es[:MaxDeltaDiffEntries]
}

// cloneCase round-trips the case through JSON so deletion never mutates the
// loaded document or its cached state.
func cloneCase(c *model.Case) (*model.Case, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return nil, fmt.Errorf("clone case: %w", err)
	}
	var out model.Case
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("clone case decode: %w", err)
	}
	return &out, nil
}

func applyDeletion(c *model.Case, t DeltaTarget) (string, error) {
	switch t.Kind {
	case "entry":
		contractKey, id := splitContractRef(t.Ref)
		if contractKey == "" {
			for _, cr := range c.OrderedContracts() {
				for _, e := range cr.Contract.Entries {
					if e.ID == id {
						contractKey = cr.Key
						break
					}
				}
				if contractKey != "" {
					break
				}
			}
		}
		ct := c.Contracts[contractKey]
		if ct == nil {
			return "", fmt.Errorf("entry deletion: contract %q not found", contractKey)
		}
		kept := ct.Entries[:0]
		removed := 0
		for _, e := range ct.Entries {
			if e != nil && e.ID == id {
				removed++
				continue
			}
			kept = append(kept, e)
		}
		if removed == 0 {
			return "", fmt.Errorf("entry deletion: no entry with id %q in contract %q", id, contractKey)
		}
		ct.Entries = kept
		return fmt.Sprintf("entry:%s:%s", contractKey, id), nil
	case "combo":
		ref := t.Ref
		if strings.HasPrefix(ref, "#") {
			idx := 0
			if _, err := fmt.Sscanf(ref[1:], "%d", &idx); err != nil {
				return "", fmt.Errorf("combo deletion: bad index %q", ref)
			}
			if idx < 0 || idx >= len(c.Allowed) {
				return "", fmt.Errorf("combo deletion: index %d out of range (0..%d)", idx, len(c.Allowed)-1)
			}
			key := model.ComboKey(c.Flags, model.NormalizeCombo(c.Flags, c.Allowed[idx]))
			c.Allowed = append(c.Allowed[:idx], c.Allowed[idx+1:]...)
			return "combo:" + key, nil
		}
		// Canonical key match against normalized declared combos.
		for i, cb := range c.Allowed {
			if model.ComboKey(c.Flags, model.NormalizeCombo(c.Flags, cb)) == ref {
				c.Allowed = append(c.Allowed[:i], c.Allowed[i+1:]...)
				return "combo:" + ref, nil
			}
		}
		return "", fmt.Errorf("combo deletion: no legal combination matching key %q", ref)
	default:
		return "", fmt.Errorf("unsupported delta target kind %q", t.Kind)
	}
}

// splitContractRef parses "contractKey:entryID" (entry ids never contain ':').
func splitContractRef(ref string) (contract, id string) {
	if i := strings.Index(ref, ":"); i >= 0 {
		return ref[:i], ref[i+1:]
	}
	return "", ref
}
