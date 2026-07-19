package controller

import "encoding/json"

// encodeJSON is a thin wrapper used by controller helpers so we can
// add hooks (e.g., field validation) without touching every call site.
func encodeJSON(v any) ([]byte, error) { return json.Marshal(v) }
