package review

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"example.com/feedback/task-45152/internal/mapping"
	"example.com/feedback/task-45152/internal/model"
	"example.com/feedback/task-45152/internal/proof"
)

// CompareVersions proves equivalence of the first two ordered contract
// versions in output-field provenance and retention level, or locates the
// first divergent contract entry and the affected release scope.
func CompareVersions(c *model.Case, comp *mapping.Compiled, g *proof.Graph) *EquivReport {
	refs := c.OrderedContracts()
	if len(refs) < 2 {
		return nil
	}
	a, b := refs[0], refs[1]
	eq := &EquivReport{
		ContractA:        a.Key,
		ContractAVersion: a.Contract.Version,
		ContractB:        b.Key,
		ContractBVersion: b.Contract.Version,
		ReleaseScope:     buildReleaseScope(c, a.Key, b.Key),
	}

	sigA := entrySignatures(c, comp, a.Key)
	sigB := entrySignatures(c, comp, b.Key)
	indexB := map[string]int{}
	for i, e := range b.Contract.Entries {
		indexB[e.ID] = i
	}
	indexA := map[string]int{}
	for i, e := range a.Contract.Entries {
		indexA[e.ID] = i
	}

	// Walk A's declared entry order; the first mismatch in this walk is the
	// first divergence the reviewer reports.
	for ord, ea := range a.Contract.Entries {
		sA := sigA[ea.ID]
		if eb, ok := indexB[ea.ID]; !ok {
			d := Divergence{Ordinal: ord, EntryID: ea.ID, Kind: "entry_removed",
				Detail: fmt.Sprintf("entry %q exists in %s (%s) but is absent from %s (%s)",
					ea.ID, a.Key, a.Contract.Version, b.Key, b.Contract.Version)}
			eq.Divergences = append(eq.Divergences, d)
			registerEquivNode(g, ea.ID, false, d.Detail)
			continue
		} else {
			_ = eb
		}
		if d := compareEntry(ord, ea.ID, sA, sigB[ea.ID], c); d != nil {
			eq.Divergences = append(eq.Divergences, *d)
			registerEquivNode(g, ea.ID, false, d.Detail)
		} else {
			eq.ComparedEntries++
			registerEquivNode(g, ea.ID, true, "provenance and retention equivalent")
		}
	}
	// Entries added in B (positioned after the A walk by their own ordinal).
	for ord, eb := range b.Contract.Entries {
		if _, ok := indexA[eb.ID]; ok {
			continue
		}
		d := Divergence{Ordinal: len(a.Contract.Entries) + ord, EntryID: eb.ID, Kind: "entry_added",
			Detail: fmt.Sprintf("entry %q is added in %s (%s) and has no counterpart in %s (%s)",
				eb.ID, b.Key, b.Contract.Version, a.Key, a.Contract.Version)}
		eq.Divergences = append(eq.Divergences, d)
		registerEquivNode(g, eb.ID, false, d.Detail)
	}

	sort.SliceStable(eq.Divergences, func(i, j int) bool {
		return eq.Divergences[i].Ordinal < eq.Divergences[j].Ordinal
	})
	eq.DivergentEntries = len(eq.Divergences)
	if eq.DivergentEntries > 0 {
		eq.Equivalent = false
		eq.FirstDivergence = &eq.Divergences[0]
	} else {
		eq.Equivalent = true
	}
	if g != nil {
		eq.ProofNodes = len(a.Contract.Entries) + len(b.Contract.Entries)
		g.Get("rollup:equivalence", "rollup", nil, func() proof.Result {
			return proof.Result{Status: map[bool]string{true: StatusHold, false: StatusViolation}[eq.Equivalent],
				Value: map[string]any{"equivalent": eq.Equivalent, "divergent": eq.DivergentEntries}}
		})
	}
	eq.SignatureHash = signatureHash(sigA, sigB)
	return eq
}

// leafSig is the canonical compared projection of one output leaf.
type leafSig struct {
	Output       string             `json:"output"`
	Provenance   []mapping.ProvStep `json:"provenance"`
	Retention    string             `json:"retention"`
	MaxRetention string             `json:"max_retention"`
	Required     bool               `json:"required"`
	Protected    bool               `json:"protected"`
	Default      string             `json:"default,omitempty"`
	WhenHash     string             `json:"when_hash"`
}

type entrySig struct {
	EntryID string    `json:"entry_id"`
	Leaves  []leafSig `json:"leaves"`
}

func entrySignatures(c *model.Case, comp *mapping.Compiled, contractKey string) map[string]entrySig {
	out := map[string]entrySig{}
	for _, cr := range comp.Contracts {
		if cr.Key != contractKey {
			continue
		}
		for _, e := range cr.Contract.Entries {
			claims := comp.ByEntry[contractKey+"/"+e.ID]
			sig := entrySig{EntryID: e.ID}
			for _, cl := range claims {
				prov := make([]mapping.ProvStep, len(cl.Provenance))
				for i, p := range cl.Provenance {
					p.DefID = lineageRoot(c, p.DefID)
					prov[i] = p
				}
				ls := leafSig{
					Output:       cl.Output,
					Provenance:   prov,
					Retention:    string(cl.Retention),
					MaxRetention: string(cl.MaxRetention),
					Required:     cl.Required,
					Protected:    cl.Protected,
					WhenHash:     mapping.ConditionHash(cl.When),
				}
				if len(cl.Default) > 0 {
					ls.Default = string(cl.Default)
				}
				sig.Leaves = append(sig.Leaves, ls)
			}
			out[e.ID] = sig
		}
	}
	return out
}

// lineageRoot follows def replacement links to the oldest ancestor so a
// renamed/replaced shared definition with identical resolved mapping compares
// as the same provenance lineage.
func lineageRoot(c *model.Case, defID string) string {
	if defID == "" {
		return ""
	}
	root := defID
	seen := map[string]bool{}
	for {
		d := c.Defs[root]
		if d == nil || d.Replaces == "" || seen[root] {
			break
		}
		seen[root] = true
		if _, ok := c.Defs[d.Replaces]; !ok {
			break
		}
		root = d.Replaces
	}
	return root
}

func compareEntry(ordinal int, entryID string, a, b entrySig, c *model.Case) *Divergence {
	bByOutput := map[string]leafSig{}
	for _, l := range b.Leaves {
		bByOutput[l.Output] = l
	}
	aByOutput := map[string]leafSig{}
	for _, l := range a.Leaves {
		aByOutput[l.Output] = l
	}
	// Walk A leaves in declaration order for the first field-level difference.
	for _, la := range a.Leaves {
		lb, ok := bByOutput[la.Output]
		if !ok {
			return &Divergence{Ordinal: ordinal, EntryID: entryID, Kind: "provenance",
				Output: la.Output, Component: "output",
				Before: la.Output, After: nil,
				Detail: fmt.Sprintf("output field %q exists in A but is missing in B", la.Output)}
		}
		if d := compareLeaf(ordinal, entryID, la, lb, c); d != nil {
			return d
		}
	}
	// Outputs present only in B.
	for _, lb := range b.Leaves {
		if _, ok := aByOutput[lb.Output]; !ok {
			return &Divergence{Ordinal: ordinal, EntryID: entryID, Kind: "provenance",
				Output: lb.Output, Component: "output",
				Before: nil, After: lb.Output,
				Detail: fmt.Sprintf("output field %q is added in B", lb.Output)}
		}
	}
	return nil
}

func compareLeaf(ordinal int, entryID string, a, b leafSig, c *model.Case) *Divergence {
	if !provEqual(a.Provenance, b.Provenance) {
		return &Divergence{Ordinal: ordinal, EntryID: entryID, Kind: "provenance",
			Output: a.Output, Component: "provenance",
			Before: a.Provenance, After: b.Provenance,
			ViaAlteration: alterationLink(c, a.Provenance, b.Provenance),
			Detail: fmt.Sprintf("output %q source provenance differs:\n  A: %s\n  B: %s",
				a.Output, provSummary(a.Provenance), provSummary(b.Provenance))}
	}
	if a.Retention != b.Retention {
		return &Divergence{Ordinal: ordinal, EntryID: entryID, Kind: "retention",
			Output: a.Output, Component: "retention",
			Before: a.Retention, After: b.Retention,
			Detail: fmt.Sprintf("output %q retention level differs: %q -> %q", a.Output, a.Retention, b.Retention)}
	}
	if a.MaxRetention != b.MaxRetention {
		return &Divergence{Ordinal: ordinal, EntryID: entryID, Kind: "retention",
			Output: a.Output, Component: "max_retention",
			Before: a.MaxRetention, After: b.MaxRetention,
			Detail: fmt.Sprintf("output %q protection cap differs: %q -> %q", a.Output, a.MaxRetention, b.MaxRetention)}
	}
	if a.Required != b.Required {
		return &Divergence{Ordinal: ordinal, EntryID: entryID, Kind: "policy",
			Output: a.Output, Component: "required",
			Before: a.Required, After: b.Required,
			Detail: fmt.Sprintf("output %q required flag differs: %t -> %t", a.Output, a.Required, b.Required)}
	}
	if a.Protected != b.Protected {
		return &Divergence{Ordinal: ordinal, EntryID: entryID, Kind: "policy",
			Output: a.Output, Component: "protected",
			Before: a.Protected, After: b.Protected,
			Detail: fmt.Sprintf("output %q protected flag differs: %t -> %t", a.Output, a.Protected, b.Protected)}
	}
	if a.Default != b.Default {
		return &Divergence{Ordinal: ordinal, EntryID: entryID, Kind: "provenance",
			Output: a.Output, Component: "default",
			Before: a.Default, After: b.Default,
			Detail: fmt.Sprintf("output %q default differs: %s -> %s", a.Output, a.Default, b.Default)}
	}
	if a.WhenHash != b.WhenHash {
		return &Divergence{Ordinal: ordinal, EntryID: entryID, Kind: "provenance",
			Output: a.Output, Component: "condition",
			Before: a.WhenHash, After: b.WhenHash,
			Detail: fmt.Sprintf("output %q conditional projection predicate differs", a.Output)}
	}
	return nil
}

func provEqual(a, b []mapping.ProvStep) bool {
	ba, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	return string(ba) == string(bb)
}

func provSummary(p []mapping.ProvStep) string {
	parts := make([]string, 0, len(p))
	for _, s := range p {
		switch s.Kind {
		case "default":
			parts = append(parts, "default")
		case "source":
			if s.Feed != "" {
				parts = append(parts, "feed:"+s.Feed)
			} else {
				parts = append(parts, s.Path)
			}
		default:
			parts = append(parts, s.Kind)
		}
	}
	return strings.Join(parts, " + ")
}

// alterationLink reports a declared definition replacement that explains a
// provenance difference (used in the divergence record).
func alterationLink(c *model.Case, a, b []mapping.ProvStep) string {
	ids := map[string]bool{}
	for _, p := range a {
		if p.DefID != "" {
			ids[p.DefID] = true
		}
	}
	for _, p := range b {
		if p.DefID != "" && ids[p.DefID] {
			return p.DefID
		}
	}
	for _, al := range c.Alterations {
		for _, p := range b {
			if p.DefID == al.Definition {
				return al.Definition + " replaces " + al.Replaces
			}
		}
	}
	return ""
}

func buildReleaseScope(c *model.Case, keyA, keyB string) *ReleaseScope {
	scope := &ReleaseScope{ContractA: keyA, ContractB: keyB}
	for _, rl := range c.Releases {
		ref := ReleaseRef{ID: rl.ID, ReleasedAt: rl.ReleasedAt}
		switch rl.Contract {
		case keyA:
			scope.ReleasesA = append(scope.ReleasesA, ref)
		case keyB:
			scope.ReleasesB = append(scope.ReleasesB, ref)
			scope.AffectedReleaseIDs = append(scope.AffectedReleaseIDs, rl.ID)
		}
	}
	sort.Slice(scope.ReleasesA, func(i, j int) bool { return scope.ReleasesA[i].ID < scope.ReleasesA[j].ID })
	sort.Slice(scope.ReleasesB, func(i, j int) bool { return scope.ReleasesB[i].ID < scope.ReleasesB[j].ID })
	sort.Strings(scope.AffectedReleaseIDs)
	aIDs := refIDs(scope.ReleasesA)
	bIDs := refIDs(scope.ReleasesB)
	if len(bIDs) > 0 {
		scope.Summary = fmt.Sprintf("divergence between contract %s and %s affects B-side releases %s (contract %s); A-side releases %s remain on %s",
			keyA, keyB, strings.Join(bIDs, ", "), keyB, joinOrNone(aIDs), keyA)
	} else {
		scope.Summary = fmt.Sprintf("no release bindings for contract %s; affected scope is contract version %s itself (A-side releases: %s)",
			keyB, keyB, joinOrNone(aIDs))
	}
	return scope
}

func refIDs(rs []ReleaseRef) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.ID)
	}
	return out
}

func joinOrNone(ss []string) string {
	if len(ss) == 0 {
		return "none"
	}
	return strings.Join(ss, ", ")
}

func registerEquivNode(g *proof.Graph, entryID string, equivalent bool, detail string) {
	if g == nil {
		return
	}
	status := StatusHold
	if !equivalent {
		status = StatusViolation
	}
	id := entryID
	g.Get("equiv:"+id, "equiv", nil, func() proof.Result {
		return proof.Result{Status: status, Reason: detail}
	})
}

func signatureHash(sigA, sigB map[string]entrySig) string {
	payload := struct {
		A map[string]entrySig `json:"a"`
		B map[string]entrySig `json:"b"`
	}{A: sigA, B: sigB}
	b, _ := json.Marshal(payload)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:32])
}
