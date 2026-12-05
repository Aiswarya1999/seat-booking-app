// helpers.go: small functions shared by all the handlers.
package handlers

import (
	"encoding/json"
	"net/http"
	"strconv"
	"github.com/go-chi/chi/v5"
)

// writeJSON sends any Go value to the client as JSON with the given HTTP status.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// errorBody is the shape of every error response.
// "code" is for programs (stable), "message" is for humans.
type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// writeError sends an error like: {"error": {"code": "...", "message": "..."}}
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]errorBody{
		"error": {Code: code, Message: message},
	})
}

// parseID reads a number from the URL (e.g. the 5 in /api/shows/5/seats).
// ok is false if it is missing, not a number, or not positive.
func parseID(r *http.Request, name string) (id int, ok bool) {
	id, err := strconv.Atoi(chi.URLParam(r, name))
	return id, err == nil && id > 0
}