package model

import (
	"fmt"
	"sort"
)

// MaxAllCombinations caps the brute-force 2^n expansion so an accidental
// all_combinations declaration cannot blow up the offline reviewer.
const MaxAllCombinations = 12

// Validate checks the declaration-level consistency of the case. It returns
// every rule error it can deterministically collect; a non-empty result means
// the review verdict must be rule_inconsistent.
func (c *Case) Validate() []RuleError {
	var errs []RuleError
	add := func(code, msg, ref string) {
		errs = append(errs, RuleError{Code: code, Message: msg, Ref: ref})
	}

	if c.Schema != "" && c.Schema != CaseSchema {
		add("SCHEMA_UNSUPPORTED", fmt.Sprintf("schema %q is not supported (want %q)", c.Schema, CaseSchema), "schema")
	}

	// ---- flags ---------------------------------------------------------
	flagSet := map[string]bool{}
	for i, f := range c.Flags {
		if f == "" {
			add("FLAG_EMPTY", "flag name must not be empty", fmt.Sprintf("flags[%d]", i))
			continue
		}
		if !validIdentifier(f) {
			add("FLAG_INVALID", fmt.Sprintf("flag name %q is not a valid identifier", f), "flags")
		}
		if flagSet[f] {
			add("FLAG_DUPLICATE", fmt.Sprintf("flag %q is declared more than once", f), "flags")
		}
		flagSet[f] = true
	}

	// ---- legal combinations -------------------------------------------
	if c.AllCombinations {
		if len(c.Flags) > MaxAllCombinations {
			add("ALL_COMBINATIONS_TOO_LARGE",
				fmt.Sprintf("all_combinations expands to 2^%d assignments; cap is %d", len(c.Flags), MaxAllCombinations),
				"all_combinations")
		}
	} else if len(c.Allowed) == 0 {
		add("EMPTY_LEGAL_COMBINATIONS",
			"no legal enablement combinations declared: provide \"allowed\" or set \"all_combinations\": true",
			"allowed")
	}
	seenCombo := map[string]int{}
	for i, combo := range c.Allowed {
		ref := fmt.Sprintf("allowed[%d]", i)
		for f := range combo {
			if !flagSet[f] {
				add("UNKNOWN_FLAG_IN_COMBO",
					fmt.Sprintf("combination %d references undeclared flag %q", i, f), ref+"."+f)
			}
		}
		key := ComboKey(c.Flags, NormalizeCombo(c.Flags, combo))
		if prev, ok := seenCombo[key]; ok {
			add("DUPLICATE_COMBO",
				fmt.Sprintf("combination %d duplicates normalized combination %d (%s)", i, prev, key), ref)
		} else {
			seenCombo[key] = i
		}
	}

	// ---- contracts -----------------------------------------------------
	if len(c.Contracts) == 0 {
		add("NO_CONTRACTS", "case declares no contract versions", "contracts")
	}
	order := c.OrderedContracts()
	if len(c.ContractOrder) > 0 {
		for _, k := range c.ContractOrder {
			if c.Contracts[k] == nil {
				add("CONTRACT_ORDER_UNKNOWN", fmt.Sprintf("contract_order references unknown contract %q", k), "contract_order")
			}
		}
	}
	for _, cr := range order {
		ct := cr.Contract
		ref := "contracts." + cr.Key
		if ct.Version == "" {
			add("CONTRACT_VERSION_MISSING", fmt.Sprintf("contract %q has no version", cr.Key), ref+".version")
		}
		if ct.ReleasedAt != "" && !ValidDate(ct.ReleasedAt) {
			add("BAD_DATE", fmt.Sprintf("contract %q released_at %q is not YYYY-MM-DD", cr.Key, ct.ReleasedAt), ref+".released_at")
		}
		if ct.DeprecatedAt != "" && !ValidDate(ct.DeprecatedAt) {
			add("BAD_DATE", fmt.Sprintf("contract %q deprecated_at %q is not YYYY-MM-DD", cr.Key, ct.DeprecatedAt), ref+".deprecated_at")
		}
		seenEntry := map[string]bool{}
		for i, e := range ct.Entries {
			eref := fmt.Sprintf("%s.entries[%d]", ref, i)
			c.validateEntry(e, flagSet, c.Defs, errs, add, eref, seenEntry)
		}
		for defID, lc := range ct.DefLifecycle {
			if lc.DeprecatedAt == "" {
				add("LIFECYCLE_DATE_MISSING", fmt.Sprintf("def_lifecycle.%s has no deprecated_at", defID), ref+".def_lifecycle."+defID)
			} else if !ValidDate(lc.DeprecatedAt) {
				add("BAD_DATE", fmt.Sprintf("def_lifecycle.%s deprecated_at %q is not YYYY-MM-DD", defID, lc.DeprecatedAt),
					ref+".def_lifecycle."+defID)
			}
		}
	}

	// ---- shared definitions --------------------------------------------
	for id, d := range c.Defs {
		dref := "defs." + id
		if d.ID == "" {
			add("DEF_ID_MISSING", fmt.Sprintf("definition key %q has no id", id), dref)
		} else if d.ID != id {
			add("DEF_ID_MISMATCH", fmt.Sprintf("definition key %q has id %q", id, d.ID), dref)
		}
		if d.DeprecatedAt != "" && !ValidDate(d.DeprecatedAt) {
			add("BAD_DATE", fmt.Sprintf("def %q deprecated_at %q is not YYYY-MM-DD", id, d.DeprecatedAt), dref+".deprecated_at")
		}
		if d.Replaces != "" {
			if _, ok := c.Defs[d.Replaces]; !ok {
				add("DANGLING_REPLACES", fmt.Sprintf("def %q replaces unknown definition %q", id, d.Replaces), dref+".replaces")
			}
		}
		if d.Merge != "" && !validMerge(d.Merge) {
			add("MERGE_STRATEGY_INVALID", fmt.Sprintf("def %q merge %q is not deep|first|replace", id, d.Merge), dref+".merge")
		}
		seenField := map[string]bool{}
		for i, f := range d.Fields {
			fref := fmt.Sprintf("%s.fields[%d]", dref, i)
			c.validateEntry(f, flagSet, c.Defs, errs, add, fref, seenField)
		}
	}

	// ---- alterations ----------------------------------------------------
	for i, a := range c.Alterations {
		aref := fmt.Sprintf("alterations[%d]", i)
		if a.Definition == "" || a.Replaces == "" {
			add("ALTERATION_INCOMPLETE", "alteration requires both definition and replaces", aref)
			continue
		}
		if _, ok := c.Defs[a.Definition]; !ok {
			add("DANGLING_ALTERATION", fmt.Sprintf("alteration names definition %q which is not declared in defs", a.Definition), aref+".definition")
		}
		if _, ok := c.Defs[a.Replaces]; !ok {
			add("DANGLING_ALTERATION", fmt.Sprintf("alteration replaces definition %q which is not declared in defs", a.Replaces), aref+".replaces")
		}
	}

	// ---- releases -------------------------------------------------------
	seenRelease := map[string]bool{}
	for i, rl := range c.Releases {
		rref := fmt.Sprintf("releases[%d]", i)
		if rl.ID == "" {
			add("RELEASE_ID_MISSING", "release has no id", rref)
		} else if seenRelease[rl.ID] {
			add("RELEASE_DUPLICATE", fmt.Sprintf("release %q declared more than once", rl.ID), rref+".id")
		}
		seenRelease[rl.ID] = true
		if _, ok := c.Contracts[rl.Contract]; !ok {
			add("RELEASE_UNKNOWN_CONTRACT",
				fmt.Sprintf("release %q binds unknown contract key %q", rl.ID, rl.Contract), rref+".contract")
		}
		if rl.ReleasedAt != "" && !ValidDate(rl.ReleasedAt) {
			add("BAD_DATE", fmt.Sprintf("release %q released_at %q is not YYYY-MM-DD", rl.ID, rl.ReleasedAt), rref+".released_at")
		}
	}

	// ---- configuration sets --------------------------------------------
	seenSet := map[string]bool{}
	for i, cs := range c.ConfigSets {
		sref := fmt.Sprintf("config_sets[%d]", i)
		if cs.ID == "" {
			add("CONFIG_SET_ID_MISSING", fmt.Sprintf("config set %d has no id", i), sref)
		} else if seenSet[cs.ID] {
			add("CONFIG_SET_DUPLICATE", fmt.Sprintf("config set %q declared more than once", cs.ID), sref+".id")
		}
		seenSet[cs.ID] = true
		if len(cs.Records) == 0 {
			add("CONFIG_SET_EMPTY", fmt.Sprintf("config set %q contains no records", cs.ID), sref+".records")
		}
		for j, rec := range cs.Records {
			if rec == nil {
				add("RECORD_NULL", fmt.Sprintf("record %d in set %q is null", j, cs.ID), fmt.Sprintf("%s.records[%d]", sref, j))
			}
		}
	}

	c.validateDeprecationMonotonic(order, add)
	return errs
}

// validateEntry checks one entry or def-field declaration.
func (c *Case) validateEntry(e *Entry, flagSet map[string]bool, defs map[string]*Def, errs []RuleError,
	add func(code, msg, ref string), ref string, seenID map[string]bool) {
	if e == nil {
		add("ENTRY_NULL", "entry declaration is null", ref)
		return
	}
	if e.ID == "" {
		add("ENTRY_ID_MISSING", "entry has no id", ref+".id")
	} else if seenID[e.ID] {
		add("ENTRY_DUPLICATE_ID", fmt.Sprintf("entry id %q is declared twice in the same scope", e.ID), ref+".id")
	}
	seenID[e.ID] = true

	if e.UseDef != "" {
		if e.Output == "" {
			add("ENTRY_OUTPUT_MISSING", fmt.Sprintf("def reference %q needs an output root", e.ID), ref+".output")
		} else if !ValidPath(e.Output) {
			add("OUTPUT_PATH_INVALID", fmt.Sprintf("output path %q is invalid", e.Output), ref+".output")
		}
		if defs[e.UseDef] == nil {
			add("DANGLING_DEF_REF", fmt.Sprintf("entry %q references unknown definition %q", e.ID, e.UseDef), ref+".use_def")
		}
	} else {
		if e.Output == "" {
			add("ENTRY_OUTPUT_MISSING", fmt.Sprintf("entry %q has no output path", e.ID), ref+".output")
		} else if !ValidPath(e.Output) {
			add("OUTPUT_PATH_INVALID", fmt.Sprintf("output path %q is invalid", e.Output), ref+".output")
		}
		if len(e.Sources) == 0 && len(e.Default) == 0 {
			// Not a rule error: a well-formed declaration may simply provide no
			// evidence yet; the review reports missing_evidence for its claim.
			_ = 0
		}
	}
	if e.Retention != "" && !ValidTier(e.Retention) {
		add("RETENTION_TIER_INVALID", fmt.Sprintf("retention %q is not one of ephemeral|hot|warm|cold|archive", e.Retention), ref+".retention")
	}
	if e.MaxRetention != "" && !ValidTier(e.MaxRetention) {
		add("RETENTION_TIER_INVALID", fmt.Sprintf("max_retention %q is not a valid tier", e.MaxRetention), ref+".max_retention")
	}
	if e.Protected {
		if e.MaxRetention == "" {
			add("PROTECTED_CAP_MISSING",
				fmt.Sprintf("protected entry %q must declare max_retention (the designated retention layer)", e.ID),
				ref+".max_retention")
		}
		if e.Retention == "" {
			add("PROTECTED_TIER_MISSING",
				fmt.Sprintf("protected entry %q must declare its retention tier", e.ID), ref+".retention")
		}
	}
	if e.Merge != "" && !validMerge(e.Merge) {
		add("MERGE_STRATEGY_INVALID", fmt.Sprintf("merge %q is not deep|first|replace", e.Merge), ref+".merge")
	}
	if e.DeprecatedAt != "" && !ValidDate(e.DeprecatedAt) {
		add("BAD_DATE", fmt.Sprintf("entry %q deprecated_at %q is not YYYY-MM-DD", e.ID, e.DeprecatedAt), ref+".deprecated_at")
	}
	for i, s := range e.Sources {
		sref := fmt.Sprintf("%s.sources[%d]", ref, i)
		if s.Feed == "" && s.Path == "" {
			add("SOURCE_EMPTY", fmt.Sprintf("source %d of entry %q has neither path nor feed", i, e.ID), sref)
		}
		if s.Path != "" && !ValidPath(s.Path) {
			add("SOURCE_PATH_INVALID", fmt.Sprintf("source path %q is invalid", s.Path), sref+".path")
		}
		if s.Retention != "" && !ValidTier(s.Retention) {
			add("RETENTION_TIER_INVALID", fmt.Sprintf("source retention %q is not a valid tier", s.Retention), sref+".retention")
		}
	}
	c.validateCondition(e.When, flagSet, ref+".when", add)
}

func (c *Case) validateCondition(cond *Condition, flagSet map[string]bool, ref string,
	add func(code, msg, ref string)) {
	if cond == nil {
		return
	}
	for i, t := range cond.All {
		c.validateTerm(t, flagSet, fmt.Sprintf("%s.all[%d]", ref, i), add)
	}
	for i, t := range cond.Any {
		c.validateTerm(t, flagSet, fmt.Sprintf("%s.any[%d]", ref, i), add)
	}
	if cond.Not != nil {
		c.validateCondition(cond.Not, flagSet, ref+".not", add)
	}
}

func (c *Case) validateTerm(t CondTerm, flagSet map[string]bool, ref string,
	add func(code, msg, ref string)) {
	if t.Flag == "" && t.Path == "" {
		add("COND_TERM_EMPTY", "condition term needs flag or path", ref)
		return
	}
	if t.Flag != "" && !flagSet[t.Flag] {
		add("UNKNOWN_FLAG_IN_CONDITION", fmt.Sprintf("condition references undeclared flag %q", t.Flag), ref+".flag")
	}
	if t.Path != "" && !ValidPath(t.Path) {
		add("COND_PATH_INVALID", fmt.Sprintf("condition path %q is invalid", t.Path), ref+".path")
	}
	switch t.Op {
	case "", "eq", "ne", "true", "false", "exists", "missing":
	default:
		add("COND_OP_INVALID", fmt.Sprintf("condition op %q is not supported", t.Op), ref+".op")
	}
	if (t.Op == "eq" || t.Op == "ne") && len(t.Value) == 0 {
		add("COND_VALUE_MISSING", fmt.Sprintf("op %s requires a value", t.Op), ref+".value")
	}
}

// validateDeprecationMonotonic enforces: versions may share a definition, but
// the deprecation date declared for it by a later-released contract must not
// be earlier than the date declared by an earlier one.
func (c *Case) validateDeprecationMonotonic(order []ContractRef,
	add func(code, msg, ref string)) {
	type decl struct {
		contract string
		date     string
		seq      int
	}
	byDef := map[string][]decl{}
	for _, cr := range order {
		for defID, lc := range cr.Contract.DefLifecycle {
			if !ValidDate(lc.DeprecatedAt) {
				continue // already reported as BAD_DATE
			}
			byDef[defID] = append(byDef[defID], decl{cr.Key, lc.DeprecatedAt, cr.Order})
		}
	}
	defIDs := make([]string, 0, len(byDef))
	for id := range byDef {
		defIDs = append(defIDs, id)
	}
	sort.Strings(defIDs)
	for _, id := range defIDs {
		ds := byDef[id]
		// Chronological by contract release date when available, else declared order.
		sort.SliceStable(ds, func(i, j int) bool {
			ri := c.Contracts[ds[i].contract].ReleasedAt
			rj := c.Contracts[ds[j].contract].ReleasedAt
			if ri != "" && rj != "" && ri != rj {
				return ri < rj
			}
			return ds[i].seq < ds[j].seq
		})
		for i := 1; i < len(ds); i++ {
			if DateLess(ds[i].date, ds[i-1].date) {
				add("DEPRECATION_MOVED_EARLIER",
					fmt.Sprintf("shared definition %q deprecation moved earlier: contract %s declares %s after %s declared %s",
						id, ds[i].contract, ds[i].date, ds[i-1].contract, ds[i-1].date),
					fmt.Sprintf("contracts.%s.def_lifecycle.%s", ds[i].contract, id))
			}
		}
	}
}

func validMerge(m string) bool {
	switch m {
	case "", "deep", "first", "replace":
		return true
	}
	return false
}

func validIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_':
		case r >= '0' && r <= '9' && i > 0:
		case r == '.' || r == '-':
		default:
			return false
		}
	}
	return true
}
