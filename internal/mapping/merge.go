package mapping

// MergeValues combines ordered fragment values according to a declarative
// merge strategy:
//
//   - "deep" (default): maps are merged recursively, later scalars override;
//   - "replace": the last present fragment replaces earlier ones wholesale;
//   - "first": the first present fragment wins (rename with fallback).
//
// Inputs are never mutated.
func MergeValues(strategy string, fragments []any) any {
	present := make([]any, 0, len(fragments))
	for _, f := range fragments {
		if f != nil {
			present = append(present, f)
		}
	}
	if len(present) == 0 {
		return nil
	}
	switch strategy {
	case "first":
		return deepCopy(present[0])
	case "replace":
		return deepCopy(present[len(present)-1])
	default: // "deep" and ""
		var acc any
		for _, f := range present {
			acc = deepMerge(acc, f)
		}
		return acc
	}
}

// deepMerge merges src into a fresh copy of dst. When both sides are objects
// the merge is recursive; otherwise src overrides.
func deepMerge(dst, src any) any {
	dm, dok := asMap(dst)
	sm, sok := asMap(src)
	if dok && sok {
		out := make(map[string]any, len(dm)+len(sm))
		for k, v := range dm {
			out[k] = deepCopy(v)
		}
		for k, v := range sm {
			if existing, ok := out[k]; ok {
				out[k] = deepMerge(existing, v)
			} else {
				out[k] = deepCopy(v)
			}
		}
		return out
	}
	return deepCopy(src)
}

func deepCopy(v any) any {
	if m, ok := asMap(v); ok {
		out := make(map[string]any, len(m))
		for k, val := range m {
			out[k] = deepCopy(val)
		}
		return out
	}
	switch t := v.(type) {
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = deepCopy(val)
		}
		return out
	default:
		return v
	}
}
