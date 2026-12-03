package mapping

import (
	"fmt"
	"strings"

	"example.com/feedback/task-45152/internal/model"
)

// Claim is one verifiable output leaf after expanding shared definitions and
// applying policy inheritance. The review iterates claims over every legal
// combination and every synthetic record.
type Claim struct {
	// ID is the globally unique claim key: contractKey/entryID/output.
	ID string
	// ContractKey is the map key of the contract version (e.g. "v1").
	ContractKey string
	// ContractVersion is the declared semver-ish version.
	ContractVersion string
	EntryID         string
	Output          string

	Required     bool
	Protected    bool
	Retention    model.Tier
	MaxRetention model.Tier
	HasCap       bool

	When    *model.Condition
	Sources []model.Source
	Default []byte // raw JSON default; nil when undeclared
	Merge   string

	// DefID/FieldIndex identify the shared-definition field this claim was
	// expanded from (empty for direct entries); they key shared eval nodes.
	DefID      string
	FieldIndex int

	// Provenance is the canonical, order-preserving source description used
	// by contract equivalence (resolved through definitions).
	Provenance []ProvStep
	// SourceCaps collects retention classifications declared on sources.
	SourceCaps []model.Tier
	// ExternalFeeds lists feed names that cannot be resolved offline.
	ExternalFeeds []string
}

// ProvStep is one canonical provenance step of an output field.
type ProvStep struct {
	Order int        `json:"order"`
	Kind  string     `json:"kind"` // source | default
	Path  string     `json:"path,omitempty"`
	Feed  string     `json:"feed,omitempty"`
	DefID string     `json:"def_id,omitempty"`
	Tier  model.Tier `json:"tier,omitempty"`
}

// Compiled is the expanded contract set.
type Compiled struct {
	Claims    []Claim
	ByEntry   map[string][]Claim // key: contractKey + "/" + entryID
	Contracts []model.ContractRef
	Flags     []string
}

// Compile expands every contract entry (including shared-definition fields)
// into flat claims. The case is expected to have passed Validate.
func Compile(c *model.Case) *Compiled {
	out := &Compiled{ByEntry: map[string][]Claim{}, Contracts: c.OrderedContracts(), Flags: c.Flags}
	for _, cr := range out.Contracts {
		ct := cr.Contract
		for _, e := range ct.Entries {
			var claims []Claim
			if e.UseDef != "" {
				def := c.Defs[e.UseDef]
				for i, f := range def.Fields {
					cl := buildClaim(cr.Key, ct.Version, e, f, def, i, joinOutput(e.Output, f.Output))
					claims = append(claims, cl)
				}
			} else {
				cl := buildClaim(cr.Key, ct.Version, e, e, nil, -1, e.Output)
				claims = append(claims, cl)
			}
			entryKey := cr.Key + "/" + e.ID
			out.ByEntry[entryKey] = append(out.ByEntry[entryKey], claims...)
			out.Claims = append(out.Claims, claims...)
		}
	}
	return out
}

func buildClaim(contractKey, version string, parent, leaf *model.Entry, def *model.Def, fieldIndex int, output string) Claim {
	merge := firstNonEmpty(leaf.Merge, parent.Merge)
	defID := ""
	if def != nil {
		defID = def.ID
		if merge == "" {
			merge = def.Merge
		}
	}
	cl := Claim{
		ID:              fmt.Sprintf("%s/%s/%s", contractKey, parent.ID, output),
		ContractKey:     contractKey,
		ContractVersion: version,
		EntryID:         parent.ID,
		Output:          output,
		Required:        leaf.Required || parent.Required,
		Protected:       leaf.Protected || parent.Protected,
		Retention:       firstTier(leaf.Retention, parent.Retention),
		MaxRetention:    firstTier(leaf.MaxRetention, parent.MaxRetention),
		HasCap:          leaf.MaxRetention != "" || parent.MaxRetention != "",
		When:            firstCondition(leaf.When, parent.When),
		Sources:         leaf.Sources,
		Default:         leaf.Default,
		Merge:           merge,
		DefID:           defID,
		FieldIndex:      fieldIndex,
	}
	for _, s := range cl.Sources {
		cl.Provenance = append(cl.Provenance, ProvStep{
			Order: len(cl.Provenance), Kind: "source", Path: s.Path, Feed: s.Feed,
			DefID: defID, Tier: s.Retention,
		})
		if s.Retention != "" {
			cl.SourceCaps = append(cl.SourceCaps, s.Retention)
		}
		if s.Feed != "" {
			cl.ExternalFeeds = append(cl.ExternalFeeds, s.Feed)
		}
	}
	if len(cl.Default) > 0 {
		cl.Provenance = append(cl.Provenance, ProvStep{Order: len(cl.Provenance), Kind: "default"})
	}
	return cl
}

func joinOutput(root, leaf string) string {
	root = strings.Trim(root, ".")
	leaf = strings.Trim(leaf, ".")
	if leaf == "" {
		return root
	}
	if root == "" {
		return leaf
	}
	return root + "." + leaf
}

func firstTier(vals ...model.Tier) model.Tier {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func firstCondition(a, b *model.Condition) *model.Condition {
	if a != nil {
		return a
	}
	return b
}
