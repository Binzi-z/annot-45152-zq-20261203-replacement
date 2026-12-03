package mapping

import (
	"encoding/json"

	"example.com/feedback/task-45152/internal/model"
)

// Evaluation reason codes (stable strings consumed by reports/tests).
const (
	ReasonActive           = "active"
	ReasonGuardFalse       = "condition_guard_false"
	ReasonMappingMissing   = "mapping_missing"
	ReasonSourceUnresolved = "source_path_unresolved"
	ReasonExternalOnly     = "external_evidence_unavailable"
	ReasonDefaultUsed      = "default_used"
	ReasonSourceValue      = "source_value"
	ReasonMerged           = "merged"
)

// StepTrace is one primitive evaluation step, counted for the naive step total
// and embedded in proof evidence.
type StepTrace struct {
	Kind   string `json:"kind"` // condition | path | merge | default
	Target string `json:"target"`
	OK     bool   `json:"ok"`
}

// EvalResult is the pure outcome of evaluating one claim on one assignment.
type EvalResult struct {
	Active   bool        `json:"active"`
	Present  bool        `json:"present"`
	Value    any         `json:"value,omitempty"`
	Reason   string      `json:"reason"`
	Traces   []StepTrace `json:"traces,omitempty"`
	UsedDef  bool        `json:"used_default,omitempty"`
	External []string    `json:"external_feeds,omitempty"`
}

// EvalClaim evaluates a compiled claim against one normalized combo and one
// synthetic record. It is the single semantic reference used by both the
// brute-force expander and the shared proof graph.
func EvalClaim(cl Claim, combo model.Combo, rec model.Record) EvalResult {
	traces := []StepTrace{}
	active := EvalCondition(cl.When, combo, rec)
	if cl.When != nil {
		traces = append(traces, StepTrace{Kind: "condition", Target: ConditionHash(cl.When), OK: active})
	}
	if !active {
		return EvalResult{Active: false, Present: false, Reason: ReasonGuardFalse, Traces: traces}
	}

	type fragment struct {
		value any
		ok    bool
		kind  string
	}
	var fragments []fragment
	external := []string{}
	resolvedConcrete := 0
	for _, s := range cl.Sources {
		if s.Feed != "" {
			external = append(external, s.Feed)
			traces = append(traces, StepTrace{Kind: "feed", Target: s.Feed, OK: false})
			continue
		}
		exists, v := ResolvePath(rec, s.Path)
		traces = append(traces, StepTrace{Kind: "path", Target: s.Path, OK: exists})
		if exists {
			resolvedConcrete++
			fragments = append(fragments, fragment{value: v, ok: true, kind: "source"})
		}
	}

	if len(fragments) > 0 {
		vals := make([]any, 0, len(fragments))
		for _, f := range fragments {
			vals = append(vals, f.value)
		}
		if len(vals) > 1 || cl.Merge != "" && cl.Merge != "first" {
			traces = append(traces, StepTrace{Kind: "merge", Target: cl.Merge, OK: true})
		}
		value := MergeValues(cl.Merge, vals)
		reason := ReasonSourceValue
		if len(vals) > 1 {
			reason = ReasonMerged
		}
		return EvalResult{Active: true, Present: true, Value: value, Reason: reason, Traces: traces, External: external}
	}

	// No concrete source produced a value: a declared default supplies one.
	if len(cl.Default) > 0 {
		var dv any
		if err := json.Unmarshal(cl.Default, &dv); err == nil {
			traces = append(traces, StepTrace{Kind: "default", Target: string(cl.Default), OK: true})
			return EvalResult{Active: true, Present: true, Value: dv, Reason: ReasonDefaultUsed,
				Traces: traces, UsedDef: true, External: external}
		}
	}

	// No evidence at all. Distinguish a contract that names no mapping from a
	// mapping whose paths are absent in the supplied deterministic records
	// and from an external-only evidence channel.
	switch {
	case len(cl.Sources) == 0:
		return EvalResult{Active: true, Present: false, Reason: ReasonMappingMissing, Traces: traces, External: external}
	case resolvedConcrete == 0 && len(external) > 0 && len(cl.Sources) == len(external):
		return EvalResult{Active: true, Present: false, Reason: ReasonExternalOnly, Traces: traces, External: external}
	default:
		return EvalResult{Active: true, Present: false, Reason: ReasonSourceUnresolved, Traces: traces, External: external}
	}
}

// StepCount returns the number of primitive traces in an evaluation.
func (r EvalResult) StepCount() int { return len(r.Traces) }
