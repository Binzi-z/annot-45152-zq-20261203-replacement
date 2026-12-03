// Package proof implements the shared representation used by scale reviews:
// a memoised directed proof graph. Every proof obligation (condition, path
// resolution, shared-definition evaluation, claim conclusion, policy check,
// aggregate rollup) is a content-keyed node with a deterministic result
// fingerprint. Snapshots of the graph can be diffed after deleting one
// declaration to count the proof nodes that actually changed.
package proof

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

// Result is the deterministic conclusion carried by a proof node.
type Result struct {
	Status string `json:"status"` // hold | violation | unknown | info
	Reason string `json:"reason,omitempty"`
	Value  any    `json:"value,omitempty"`
}

// Node is one memoised proof node.
type Node struct {
	Key         string   `json:"key"`
	Kind        string   `json:"kind"`
	Status      string   `json:"status"`
	Fingerprint string   `json:"fingerprint"`
	Deps        []string `json:"deps,omitempty"`

	result Result
}

// Result returns the computed result.
func (n *Node) Result() Result { return n.result }

// Graph is a content-addressed memoisation graph.
type Graph struct {
	nodes  map[string]*Node
	hits   int
	misses int
}

// New creates an empty graph.
func New() *Graph {
	return &Graph{nodes: map[string]*Node{}}
}

// Get returns the node for key, computing it with fn on first use. Repeated
// calls with the same key reuse the node (memo hit) and ignore the supplied
// kind/deps/fn.
func (g *Graph) Get(key, kind string, deps []string, fn func() Result) *Node {
	if n, ok := g.nodes[key]; ok {
		g.hits++
		return n
	}
	g.misses++
	res := fn()
	n := &Node{
		Key:         key,
		Kind:        kind,
		Status:      res.Status,
		Fingerprint: Fingerprint(kind, res),
		Deps:        append([]string(nil), deps...),
		result:      res,
	}
	g.nodes[key] = n
	return n
}

// Len returns the number of unique nodes.
func (g *Graph) Len() int { return len(g.nodes) }

// Hits returns memo-reuse count.
func (g *Graph) Hits() int { return g.hits }

// Misses returns first-computation count.
func (g *Graph) Misses() int { return g.misses }

// SnapshotNode is the stable diffable projection of a node.
type SnapshotNode struct {
	Kind        string `json:"kind"`
	Status      string `json:"status"`
	Fingerprint string `json:"fingerprint"`
}

// Snapshot returns key -> projection.
func (g *Graph) Snapshot() map[string]SnapshotNode {
	out := make(map[string]SnapshotNode, len(g.nodes))
	for k, n := range g.nodes {
		out[k] = SnapshotNode{Kind: n.Kind, Status: n.Status, Fingerprint: n.Fingerprint}
	}
	return out
}

// Fingerprint is the deterministic content hash of a node conclusion.
func Fingerprint(kind string, r Result) string {
	payload := struct {
		Kind   string `json:"kind"`
		Status string `json:"status"`
		Reason string `json:"reason"`
		Value  any    `json:"value"`
	}{Kind: kind, Status: r.Status, Reason: r.Reason, Value: r.Value}
	b, err := json.Marshal(payload)
	if err != nil {
		b = []byte(kind + "|" + r.Status + "|" + r.Reason)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}

// Change kinds.
const (
	ChangeChanged = "changed" // same key, different fingerprint
	ChangeRemoved = "removed" // key present before, absent after
	ChangeAdded   = "added"   // key absent before, present after
)

// DiffEntry is one node difference.
type DiffEntry struct {
	Key          string `json:"key"`
	Kind         string `json:"kind"`
	Change       string `json:"change"`
	BeforeStatus string `json:"before_status,omitempty"`
	AfterStatus  string `json:"after_status,omitempty"`
	BeforeFP     string `json:"before_fingerprint,omitempty"`
	AfterFP      string `json:"after_fingerprint,omitempty"`
}

// Diff is the ordered graph snapshot difference.
type Diff struct {
	Changed []DiffEntry `json:"changed"`
	Removed []DiffEntry `json:"removed"`
	Added   []DiffEntry `json:"added"`
}

// Affected returns changed+removed+added entries (the proof nodes whose
// existence or conclusion changed).
func (d Diff) Affected() []DiffEntry {
	out := make([]DiffEntry, 0, len(d.Changed)+len(d.Removed)+len(d.Added))
	out = append(out, d.Changed...)
	out = append(out, d.Removed...)
	out = append(out, d.Added...)
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// Counts returns the three component counts.
func (d Diff) Counts() (changed, removed, added int) {
	return len(d.Changed), len(d.Removed), len(d.Added)
}

// DiffSnapshots compares two snapshots and returns deterministic, key-sorted
// differences.
func DiffSnapshots(before, after map[string]SnapshotNode) Diff {
	var d Diff
	for k, b := range before {
		a, ok := after[k]
		switch {
		case !ok:
			d.Removed = append(d.Removed, DiffEntry{
				Key: k, Kind: b.Kind, Change: ChangeRemoved,
				BeforeStatus: b.Status, BeforeFP: b.Fingerprint,
			})
		case a.Fingerprint != b.Fingerprint:
			d.Changed = append(d.Changed, DiffEntry{
				Key: k, Kind: b.Kind, Change: ChangeChanged,
				BeforeStatus: b.Status, AfterStatus: a.Status,
				BeforeFP: b.Fingerprint, AfterFP: a.Fingerprint,
			})
		}
	}
	for k, a := range after {
		if _, ok := before[k]; !ok {
			d.Added = append(d.Added, DiffEntry{
				Key: k, Kind: a.Kind, Change: ChangeAdded,
				AfterStatus: a.Status, AfterFP: a.Fingerprint,
			})
		}
	}
	sortEntries(d.Changed)
	sortEntries(d.Removed)
	sortEntries(d.Added)
	return d
}

func sortEntries(es []DiffEntry) {
	sort.Slice(es, func(i, j int) bool { return es[i].Key < es[j].Key })
}
