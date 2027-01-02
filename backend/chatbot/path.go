package chatbot

import (
	"encoding/json"
	"strconv"
	"strings"
)

// pick follows a dotted path through a JSON value. A segment is a key, an index (items.0) or a wildcard
// (items.* or items[*]), which collects the rest of the path from every item into a list (Keyur, Dec 27:
// "traverse through the array"). A path that leads nowhere answers nil.
func pick(v any, path string) any {
	path = strings.ReplaceAll(strings.ReplaceAll(path, "[*]", ".*"), "[", ".")
	path = strings.ReplaceAll(path, "]", "")
	var segs []string
	for _, s := range strings.Split(path, ".") {
		if s = strings.TrimSpace(s); s != "" {
			segs = append(segs, s)
		}
	}
	return walk(v, segs)
}

func walk(v any, segs []string) any {
	if len(segs) == 0 {
		return v
	}
	seg, rest := segs[0], segs[1:]
	switch x := v.(type) {
	case map[string]any:
		if seg == "*" {
			out := []any{}
			for _, k := range sortedKeys(x) {
				if r := walk(x[k], rest); r != nil {
					out = appendFlat(out, r, len(rest) > 0 && hasWildcard(rest))
				}
			}
			return out
		}
		return walk(x[seg], rest)
	case []any:
		if seg == "*" {
			out := []any{}
			for _, item := range x {
				if r := walk(item, rest); r != nil {
					out = appendFlat(out, r, hasWildcard(rest))
				}
			}
			return out
		}
		i, err := strconv.Atoi(seg)
		if err != nil || i < 0 || i >= len(x) {
			return nil
		}
		return walk(x[i], rest)
	}
	return nil
}

func hasWildcard(segs []string) bool {
	for _, s := range segs {
		if s == "*" {
			return true
		}
	}
	return false
}

// appendFlat keeps a list of lists flat when two wildcards meet (data.*.photos.*.url).
func appendFlat(out []any, r any, flat bool) []any {
	if l, ok := r.([]any); ok && flat {
		return append(out, l...)
	}
	return append(out, r)
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}

// text is how a variable reads in a message or a condition: a number without a needless .0, a list or
// an object as JSON.
func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

// list is a variable as a list of texts: a list's items, or one text as a list of one.
func list(v any) []string {
	switch x := v.(type) {
	case nil:
		return nil
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			if t := strings.TrimSpace(text(item)); t != "" {
				out = append(out, t)
			}
		}
		return out
	case []string:
		return x
	default:
		if t := strings.TrimSpace(text(x)); t != "" {
			return []string{t}
		}
	}
	return nil
}
