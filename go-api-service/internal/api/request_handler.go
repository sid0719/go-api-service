package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// requestBody is the expected JSON body for POST /request.
type requestBody struct {
	UserID  string          `json:"user_id"`
	Payload json.RawMessage `json:"payload"`
}

// handleRequest processes POST /request.
//
// Validation:
//   - Body must be valid JSON.
//   - user_id must be present and non-empty.
//   - payload must be present (any JSON value, including null is rejected).
//
// On success the response is 201 Created with the accepted envelope.
// On rate-limit breach the response is 429 Too Many Requests.
// Standard rate-limit headers are set on every response.
func (s *Server) handleRequest(w http.ResponseWriter, r *http.Request) {
	var body requestBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON",
			"request body must be valid JSON with user_id (string) and payload (any JSON value)")
		return
	}

	userID := strings.TrimSpace(body.UserID)
	if userID == "" {
		writeError(w, http.StatusBadRequest, "MISSING_USER_ID",
			"user_id is required and must not be empty")
		return
	}

	if len(body.Payload) == 0 || string(body.Payload) == "null" {
		writeError(w, http.StatusBadRequest, "MISSING_PAYLOAD",
			"payload is required; any JSON value except null is accepted")
		return
	}

	result := s.limiter.Allow(userID)

	// Always emit standard rate-limit headers so clients can self-throttle.
	w.Header().Set("X-RateLimit-Limit", "5")
	w.Header().Set("X-RateLimit-Window", "60s")
	w.Header().Set("X-RateLimit-Remaining", fmt.Sprintf("%d", result.RemainingInWindow))

	if !result.Allowed {
		writeJSON(w, http.StatusTooManyRequests, envelope{
			"error": envelope{
				"code": "RATE_LIMIT_EXCEEDED",
				"message": "rate limit exceeded: maximum 5 accepted requests per " +
					"60-second rolling window for this user_id",
			},
			"user_id":            userID,
			"accepted_in_window": result.AcceptedInWindow,
			"remaining_in_window": 0,
		})
		return
	}

	writeJSON(w, http.StatusCreated, envelope{
		"accepted":            true,
		"user_id":             userID,
		"accepted_in_window":  result.AcceptedInWindow,
		"remaining_in_window": result.RemainingInWindow,
	})
}

// handleStats processes GET /stats.
//
// Returns per-user stats and global aggregates.
// accepted_in_window reflects the live rolling window at the time of the call.
// rejected_total is cumulative (never resets while the server is running).
func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	users, global := s.limiter.Stats()
	writeJSON(w, http.StatusOK, envelope{
		"window_seconds": 60,
		"max_per_window": 5,
		"algorithm":      "sliding_window_log",
		"users":          users,
		"global":         global,
	})
}
