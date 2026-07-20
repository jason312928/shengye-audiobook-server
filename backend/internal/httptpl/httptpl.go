// Package httptpl contains the small set of HTTP-template helpers
// shared by the TTS and ASR online dispatchers. The two stages need
// the same machinery to talk to user-defined third-party HTTP APIs:
//
//   - Render: substitute ${var} placeholders inside a JSON body
//     template using a flat map of string variables.
//   - Extract: walk a JSON response with a simple path expression
//     like "$.data.text" or "$.result[0].audio_b64" and return the
//     value as a string (empty when the path does not exist).
//
// The path language intentionally covers what 95% of third-party TTS
// / ASR gateways return: leading "$", then dot-separated field names,
// with optional "[i]" array indexing. Anything fancier should be
// done in user code by adding a dedicated provider; the generic
// provider is the escape hatch, not a programming language.
package httptpl

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Vars is the flat key→value map fed to Render. All values are
// stringified via fmt.Sprint before substitution, so callers can pass
// numbers, strings, or pre-encoded base64.
type Vars map[string]any

// Render substitutes ${name} (or $name) placeholders inside src with
// values from vars. Unknown placeholders are left untouched so the
// caller's downstream JSON parser produces a more informative error
// than an empty string. The substitution runs on a copy of src.
func Render(src string, vars Vars) string {
	if len(vars) == 0 {
		return src
	}
	out := src
	for k, v := range vars {
		out = replaceAll(out, "${"+k+"}", stringify(v))
		out = replaceAll(out, "$"+k, stringify(v))
	}
	return out
}

func stringify(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	case bool:
		return strconv.FormatBool(x)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return fmt.Sprint(x)
	}
}

// replaceAll is a tiny strings.ReplaceAll wrapper so the file does
// not need an extra import for a single call site.
func replaceAll(s, old, new string) string {
	if old == "" {
		return s
	}
	return strings.ReplaceAll(s, old, new)
}

// Extract walks raw JSON with a dotted path. The path must start
// with "$" (the JSONPath root) which is dropped. Field names are
// separated by "."; array indices use "[i]" right after a field, e.g.
//
//	$.text                  → top-level "text"
//	$.data.text             → nested object
//	$.choices[0].message    → first array element
//
// A bare "$" (or empty path) returns "" — callers must point at a
// concrete field. When any segment is missing the function returns
// "" as well; the generic provider surfaces that to the user.
func Extract(raw []byte, path string) string {
	raw = []byte(strings.TrimSpace(string(raw)))
	if len(raw) == 0 {
		return ""
	}
	path = strings.TrimSpace(path)
	if path == "" || path == "$" {
		return ""
	}
	if !strings.HasPrefix(path, "$") {
		return ""
	}
	path = strings.TrimPrefix(path, "$")
	path = strings.TrimPrefix(path, ".")

	var any any
	if err := json.Unmarshal(raw, &any); err != nil {
		return ""
	}
	cur := any
	for _, seg := range splitPath(path) {
		cur = step(cur, seg)
		if cur == nil {
			return ""
		}
	}
	return scalarAsString(cur)
}

// splitPath turns "data.choices[0].text" into
// ["data", "choices[0]", "text"]. We split on "." first and then peel
// off any "[i]" suffix so the step function only deals with either a
// field name or a "name[i]" form.
func splitPath(p string) []string {
	parts := strings.Split(p, ".")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		out = append(out, part)
	}
	return out
}

// step advances one segment. The segment is either "field", "field[i]"
// or just "[i]" (index into the current value). "field[i]" means
// traverse into the named field first, then take the i-th element.
func step(v any, seg string) any {
	if v == nil {
		return nil
	}
	name, idx, hasIdx := splitSegment(seg)
	if name != "" {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[name]
		if v == nil {
			return nil
		}
	}
	if hasIdx {
		arr, ok := v.([]any)
		if !ok {
			return nil
		}
		if idx < 0 || idx >= len(arr) {
			return nil
		}
		v = arr[idx]
	}
	return v
}

func splitSegment(seg string) (name string, idx int, hasIdx bool) {
	open := strings.Index(seg, "[")
	close := strings.LastIndex(seg, "]")
	if open >= 0 && close > open {
		name = seg[:open]
		i, err := strconv.Atoi(seg[open+1 : close])
		if err != nil {
			return seg, 0, false
		}
		return name, i, true
	}
	return seg, 0, false
}

func scalarAsString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		// Render integers without a trailing ".0".
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case json.Number:
		return string(x)
	case []byte:
		return string(x)
	case map[string]any, []any:
		raw, err := json.Marshal(x)
		if err != nil {
			return ""
		}
		return string(raw)
	default:
		return fmt.Sprint(x)
	}
}
