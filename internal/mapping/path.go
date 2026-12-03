package mapping

import (
	"encoding/json"
	"reflect"
	"strings"

	"example.com/feedback/task-45152/internal/model"
)

// asMap accepts both the plain JSON object type and the named model.Record
// map type (a concrete type assertion to map[string]any alone would reject the
// named root record).
func asMap(v any) (map[string]any, bool) {
	switch m := v.(type) {
	case map[string]any:
		return m, true
	case model.Record:
		return map[string]any(m), true
	default:
		return nil, false
	}
}

// ResolvePath walks a dotted selector through a JSON record. It returns
// exists=false when any segment is missing or the intermediate value is not
// an object. A JSON null at the final segment counts as present with nil value.
func ResolvePath(rec model.Record, path string) (exists bool, value any) {
	if path == "" {
		return false, nil
	}
	segments := strings.Split(path, ".")
	var cur any = rec
	for i, seg := range segments {
		m, ok := asMap(cur)
		if !ok {
			return false, nil
		}
		v, ok := m[seg]
		if !ok {
			return false, nil
		}
		if i == len(segments)-1 {
			return true, v
		}
		cur = v
	}
	return false, nil
}

// CanonicalJSON renders a value deterministically (map keys sorted by
// encoding/json). Used for fingerprints and condition comparison.
func CanonicalJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

// EqualJSON compares a raw JSON term value against a resolved record value by
// decoding both through the same JSON number semantics.
func EqualJSON(raw json.RawMessage, got any) bool {
	var want any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &want); err != nil {
			return false
		}
	}
	return reflect.DeepEqual(normalize(want), normalize(got))
}

// normalize converts values through a JSON round trip so numbers compare as
// float64 and maps have plain map[string]any shape.
func normalize(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		return v
	}
	return out
}
