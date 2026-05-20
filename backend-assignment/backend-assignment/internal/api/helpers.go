package api

import (
	"encoding/json"
	"net/http"
)

// envelope is the standard top-level JSON wrapper.
type envelope map[string]any

// writeJSON serialises data as JSON and writes it with the given HTTP status.
// The Content-Type header is always set to application/json.
func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ") // pretty-print for readability during evaluation
	_ = enc.Encode(data)
}

// writeError writes a structured JSON error body.
// Shape: {"error": {"code": "...", "message": "..."}}
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, envelope{
		"error": envelope{
			"code":    code,
			"message": message,
		},
	})
}

// decodeJSON reads and decodes a JSON request body into dst.
// Returns a descriptive error suitable for exposing to the caller.
func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}
