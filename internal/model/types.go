// Package model defines the finite, versioned log-egress contract syntax and
// the deterministic review-case document consumed by the logreview tool.
//
// The same vocabulary is published as schema/logreview-case.schema.json.
// A case bundles two synthetic configuration sets, the declared legal
// enablement combinations (flags), one or more contract versions, shared
// intermediate definitions, and release bindings.
package model

import "encoding/json"

const (
	// CaseSchema is the accepted case-document schema identifier.
	CaseSchema = "logreview.case/v1"
	// ReportSchema is the emitted report schema identifier.
	ReportSchema = "logreview.report/v1"
)

// Verdict is the top-level review conclusion. The three distinctions required
// by the task are rule_inconsistent (the declarations contradict themselves),
// compliant (every claim is provably satisfied) and missing_evidence (a
// well-formed rule leaves a claim without derivable evidence). A proved
// counterexample is reported as non_compliant with concrete witnesses.
type Verdict string

const (
	VerdictCompliant       Verdict = "compliant"
	VerdictNonCompliant    Verdict = "non_compliant"
	VerdictMissingEvidence Verdict = "missing_evidence"
	VerdictInconsistent    Verdict = "rule_inconsistent"
)

// Tier is a retention layer. Larger rank means a longer / looser retention
// layer (see retention.Rank). "archive" is the loosest layer used by the
// public seed sample.
type Tier string

const (
	TierEphemeral Tier = "ephemeral"
	TierHot       Tier = "hot"
	TierWarm      Tier = "warm"
	TierCold      Tier = "cold"
	TierArchive   Tier = "archive"
)

// Combo is one legal enablement assignment: flag name -> enabled. Flags
// omitted from a combo are normalised to false by combo.Normalize.
type Combo map[string]bool

// Case is the root review document.
type Case struct {
	Schema          string               `json:"schema"`
	Name            string               `json:"name"`
	Description     string               `json:"description,omitempty"`
	Flags           []string             `json:"flags"`
	Allowed         []Combo              `json:"allowed,omitempty"`
	AllCombinations bool                 `json:"all_combinations,omitempty"`
	ContractOrder   []string             `json:"contract_order,omitempty"`
	Contracts       map[string]*Contract `json:"contracts"`
	Defs            map[string]*Def      `json:"defs,omitempty"`
	Alterations     []Alteration         `json:"alterations,omitempty"`
	Releases        []Release            `json:"releases,omitempty"`
	ConfigSets      []ConfigSet          `json:"config_sets"`

	sourcePath string `json:"-"`
}

// Alteration records that definition Definition replaces the older
// definition Replaces (the seed document uses the singular "alteration").
type Alteration struct {
	Definition string `json:"definition"`
	Replaces   string `json:"replaces"`
}

// Release binds a release identifier to the contract key it ships.
type Release struct {
	ID         string `json:"id"`
	Contract   string `json:"contract"`
	ReleasedAt string `json:"released_at,omitempty"`
}

// Contract is one version of the egress contract.
type Contract struct {
	Version      string               `json:"version"`
	ReleasedAt   string               `json:"released_at,omitempty"`
	DeprecatedAt string               `json:"deprecated_at,omitempty"`
	Entries      []*Entry             `json:"entries"`
	DefLifecycle map[string]Lifecycle `json:"def_lifecycle,omitempty"`
}

// Lifecycle is a version-scoped declaration of a shared definition's
// deprecation date. Across contract versions sharing a definition the date
// may move later but never earlier.
type Lifecycle struct {
	DeprecatedAt string `json:"deprecated_at"`
	Note         string `json:"note,omitempty"`
}

// Def is a shared intermediate mapping definition. Fields are leaf mapping
// declarations; an Entry references a Def through UseDef and supplies an
// output root.
type Def struct {
	ID           string   `json:"id"`
	Description  string   `json:"description,omitempty"`
	DeprecatedAt string   `json:"deprecated_at,omitempty"`
	Replaces     string   `json:"replaces,omitempty"`
	Merge        string   `json:"merge,omitempty"`
	Fields       []*Entry `json:"fields"`
}

// Entry is one contract declaration (a mapping leaf, or a def reference).
// It is also reused as a Def.Field leaf specification.
type Entry struct {
	ID           string          `json:"id"`
	UseDef       string          `json:"use_def,omitempty"`
	Output       string          `json:"output"`
	Required     bool            `json:"required,omitempty"`
	Protected    bool            `json:"protected,omitempty"`
	Retention    Tier            `json:"retention,omitempty"`
	MaxRetention Tier            `json:"max_retention,omitempty"`
	Default      json.RawMessage `json:"default,omitempty"`
	When         *Condition      `json:"when,omitempty"`
	Sources      []Source        `json:"sources,omitempty"`
	Merge        string          `json:"merge,omitempty"`
	IntroducedIn string          `json:"introduced_in,omitempty"`
	DeprecatedAt string          `json:"deprecated_at,omitempty"`
	Note         string          `json:"note,omitempty"`
}

// Source is one provenance selector. Path addresses a dotted path inside a
// synthetic configuration record. Feed names an external evidence channel
// that is absent from the offline bundle (yields missing evidence).
type Source struct {
	Path      string `json:"path"`
	Retention Tier   `json:"retention,omitempty"`
	Feed      string `json:"feed,omitempty"`
	As        string `json:"as,omitempty"`
}

// Condition is a finite boolean predicate over flags and/or record paths.
type Condition struct {
	All []CondTerm `json:"all,omitempty"`
	Any []CondTerm `json:"any,omitempty"`
	Not *Condition `json:"not,omitempty"`
}

// CondTerm is one predicate atom. Exactly one of Flag/Path is set.
type CondTerm struct {
	Flag  string          `json:"flag,omitempty"`
	Path  string          `json:"path,omitempty"`
	Op    string          `json:"op,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
}

// ConfigSet is one of the two deterministic synthetic configuration sets.
type ConfigSet struct {
	ID      string   `json:"id"`
	Records []Record `json:"records"`
}

// Record is one synthetic configuration/log record (arbitrary JSON object).
type Record map[string]any

// RuleError is a declaration-level inconsistency that prevents a well-defined
// review. It is never a compliance finding.
type RuleError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Ref     string `json:"ref,omitempty"`
}

// ContractRef pairs a map key with its contract for deterministic iteration.
type ContractRef struct {
	Key      string
	Contract *Contract
	Order    int
}

// OrderedContracts returns contracts in ContractOrder when declared (any
// listed key missing is reported by Validate); otherwise map keys sorted.
func (c *Case) OrderedContracts() []ContractRef {
	if len(c.ContractOrder) > 0 {
		out := make([]ContractRef, 0, len(c.ContractOrder))
		for i, k := range c.ContractOrder {
			if ct := c.Contracts[k]; ct != nil {
				out = append(out, ContractRef{Key: k, Contract: ct, Order: i})
			}
		}
		return out
	}
	keys := make([]string, 0, len(c.Contracts))
	for k := range c.Contracts {
		keys = append(keys, k)
	}
	sortStrings(keys)
	out := make([]ContractRef, 0, len(keys))
	for i, k := range keys {
		out = append(out, ContractRef{Key: k, Contract: c.Contracts[k], Order: i})
	}
	return out
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j-1] > s[j]; j-- {
			s[j-1], s[j] = s[j], s[j-1]
		}
	}
}
