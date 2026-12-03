package review

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"example.com/feedback/task-45152/internal/model"
	"example.com/feedback/task-45152/internal/proof"
)

// Check statuses.
const (
	StatusHold      = "hold"      // provably satisfied
	StatusViolation = "violation" // concrete counterexample / policy breach
	StatusUnknown   = "unknown"   // genuine missing evidence
)

// Check kinds.
const (
	KindRequiredPersistence = "required_persistence"
	KindProtectedRetention  = "protected_retention"
)

// MaxCounterexamples bounds the witness list embedded in a report; the full
// count is always reported.
const MaxCounterexamples = 12

// Report is the deterministic, recomputable review conclusion.
type Report struct {
	Tool        string            `json:"tool"`
	Schema      string            `json:"schema"`
	CaseName    string            `json:"case_name"`
	CasePath    string            `json:"case_path,omitempty"`
	Verdict     model.Verdict     `json:"verdict"`
	RuleErrors  []model.RuleError `json:"rule_errors,omitempty"`
	Summary     Summary           `json:"summary"`
	Checks      []Check           `json:"checks"`
	Equivalence *EquivReport      `json:"equivalence,omitempty"`
	Proof       *ProofStats       `json:"proof,omitempty"`
	Delta       *DeltaReport      `json:"delta,omitempty"`
	Hash        string            `json:"canonical_hash"`
}

// Summary holds aggregate counts.
type Summary struct {
	Contracts           int `json:"contracts"`
	Flags               int `json:"flags"`
	LegalCombinations   int `json:"legal_combinations"`
	ConfigSets          int `json:"config_sets"`
	ConfigRecords       int `json:"config_records"`
	Claims              int `json:"claims"`
	RequiredChecks      int `json:"required_checks"`
	ProtectedChecks     int `json:"protected_checks"`
	HoldChecks          int `json:"hold_checks"`
	ViolationChecks     int `json:"violation_checks"`
	UnknownChecks       int `json:"unknown_checks"`
	CounterexampleTotal int `json:"counterexample_total"`
}

// Check is one verified obligation.
type Check struct {
	ID                  string           `json:"id"`
	Kind                string           `json:"kind"`
	Contract            string           `json:"contract"`
	Version             string           `json:"contract_version,omitempty"`
	Entry               string           `json:"entry"`
	Output              string           `json:"output"`
	Status              string           `json:"status"`
	Reason              string           `json:"reason,omitempty"`
	NodeKey             string           `json:"node_key,omitempty"`
	Evidence            *CheckEvidence   `json:"evidence,omitempty"`
	Counterexamples     []Counterexample `json:"counterexamples,omitempty"`
	CounterexampleTotal int              `json:"counterexample_total,omitempty"`
}

// CheckEvidence carries the recomputable numbers behind a check.
type CheckEvidence struct {
	Required      bool     `json:"required,omitempty"`
	Protected     bool     `json:"protected,omitempty"`
	Evaluations   int      `json:"evaluations,omitempty"`
	Present       int      `json:"present,omitempty"`
	Absent        int      `json:"absent,omitempty"`
	GuardInactive int      `json:"guard_inactive,omitempty"`
	Retention     string   `json:"retention,omitempty"`
	Cap           string   `json:"cap,omitempty"`
	EffectiveCap  string   `json:"effective_cap,omitempty"`
	SourceCaps    []string `json:"source_caps,omitempty"`
	OutputRank    int      `json:"output_rank,omitempty"`
	CapRank       int      `json:"cap_rank,omitempty"`
}

// Counterexample is one concrete (combo, config record) witness.
type Counterexample struct {
	ComboKey  string      `json:"combo_key"`
	Combo     model.Combo `json:"combo"`
	ConfigSet string      `json:"config_set"`
	RecordID  string      `json:"record_id"`
	Output    string      `json:"output"`
	Reason    string      `json:"reason"`
}

// ProofStats describes the expansion / shared representation used.
type ProofStats struct {
	Mode                  string           `json:"mode"` // brute | shared
	AutoSelected          bool             `json:"auto_selected,omitempty"`
	LegalCombinations     int              `json:"legal_combinations"`
	ConfigRecords         int              `json:"config_records"`
	Claims                int              `json:"claims"`
	NaiveClaimEvaluations int              `json:"naive_claim_evaluations"`
	NaiveSteps            int              `json:"naive_steps"`
	GraphNodes            int              `json:"graph_nodes,omitempty"`
	MemoHits              int              `json:"memo_hits,omitempty"`
	ComboExpansions       []ComboExpansion `json:"combo_expansions,omitempty"`
	Crosscheck            *Crosscheck      `json:"crosscheck,omitempty"`
}

// ComboExpansion records the independent expansion of one legal combo in
// brute-force mode.
type ComboExpansion struct {
	ComboKey    string `json:"combo_key"`
	Evaluations int    `json:"evaluations"`
	Steps       int    `json:"steps"`
}

// Crosscheck records agreement between the brute and shared analyses.
type Crosscheck struct {
	Mode           string   `json:"mode"`
	Agree          bool     `json:"agree"`
	ComparedChecks int      `json:"compared_checks"`
	Mismatches     []string `json:"mismatches,omitempty"`
}

// EquivReport is the two-version equivalence proof.
type EquivReport struct {
	Equivalent       bool          `json:"equivalent"`
	ContractA        string        `json:"contract_a"`
	ContractAVersion string        `json:"contract_a_version"`
	ContractB        string        `json:"contract_b"`
	ContractBVersion string        `json:"contract_b_version"`
	ComparedEntries  int           `json:"compared_entries"`
	DivergentEntries int           `json:"divergent_entries"`
	FirstDivergence  *Divergence   `json:"first_divergence,omitempty"`
	Divergences      []Divergence  `json:"divergences,omitempty"`
	ReleaseScope     *ReleaseScope `json:"release_scope,omitempty"`
	ProofNodes       int           `json:"proof_nodes,omitempty"`
	SignatureHash    string        `json:"signature_hash,omitempty"`
}

// Divergence points at the first contract entry where two versions differ in
// output provenance or retention level.
type Divergence struct {
	Ordinal       int    `json:"ordinal"`
	EntryID       string `json:"entry_id"`
	Kind          string `json:"kind"` // provenance | retention | entry_added | entry_removed
	Output        string `json:"output,omitempty"`
	Component     string `json:"component,omitempty"` // provenance | retention | max_retention
	Before        any    `json:"before,omitempty"`
	After         any    `json:"after,omitempty"`
	Detail        string `json:"detail"`
	ViaAlteration string `json:"via_alteration,omitempty"`
}

// ReleaseScope lists the releases bound to each compared contract version.
type ReleaseScope struct {
	ContractA          string       `json:"contract_a"`
	ReleasesA          []ReleaseRef `json:"releases_a"`
	ContractB          string       `json:"contract_b"`
	ReleasesB          []ReleaseRef `json:"releases_b"`
	AffectedReleaseIDs []string     `json:"affected_release_ids"`
	Summary            string       `json:"summary"`
}

// ReleaseRef is a release binding projection.
type ReleaseRef struct {
	ID         string `json:"id"`
	ReleasedAt string `json:"released_at,omitempty"`
}

// DeltaTarget identifies the declaration removed for the delta metric.
type DeltaTarget struct {
	Kind string `json:"kind"` // entry | combo
	Ref  string `json:"ref"`  // entry id, or combo key/index
}

// DeltaReport counts proof nodes that actually changed after one deletion.
type DeltaReport struct {
	Target             DeltaTarget   `json:"target"`
	BaselineVerdict    model.Verdict `json:"baseline_verdict"`
	MutatedVerdict     model.Verdict `json:"mutated_verdict"`
	BaselineNodes      int           `json:"baseline_nodes"`
	MutatedNodes       int           `json:"mutated_nodes"`
	FingerprintChanged int           `json:"fingerprint_changed"`
	RemovedNodes       int           `json:"removed_nodes"`
	AddedNodes         int           `json:"added_nodes"`
	ChangedProofNodes  int           `json:"changed_proof_nodes"` // changed+removed+added
	Diff               proof.Diff    `json:"diff"`
	DetailTruncated    bool          `json:"detail_truncated,omitempty"`
}

// Encode serialises the report as deterministic indented JSON with a trailing
// newline.
func Encode(r *Report) ([]byte, error) {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// FinalizeHash fills CanonicalHash from the report content (the hash field
// itself is blanked during hashing).
func (r *Report) FinalizeHash() {
	old := r.Hash
	r.Hash = ""
	b, err := json.Marshal(r)
	if err != nil {
		r.Hash = old
		return
	}
	sum := sha256.Sum256(b)
	r.Hash = hex.EncodeToString(sum[:32])
}
