package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/akyrey/plumb/internal/awsx"
)

// Error codes returned in the error envelope.
const (
	CodeBadRequest    = "bad_request"
	CodeCredentials   = "credentials"
	CodeConfirm       = "confirmation_required"
	CodeConflict      = "conflict"
	CodeNotFound      = "not_found"
	CodeUpstream      = "upstream"
	CodeUnauthorized  = "unauthorized"
	CodeConfig        = "config"
	CodeNotConfigured = "not_configured"
	// CodeRoleNotChosen: signed in, but the account and role are not picked yet.
	CodeRoleNotChosen = "role_not_chosen"
	// CodeReadOnly: the team config cannot be changed from plumb.
	CodeReadOnly = "read_only"
)

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type envelope struct {
	Data  any        `json:"data,omitempty"`
	Error *errorBody `json:"error,omitempty"`
}

// maxBodyBytes bounds JSON request bodies.
const maxBodyBytes = 1 << 20

func writeJSON(w http.ResponseWriter, status int, v envelope) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("write response", "err", err)
	}
}

func ok(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, envelope{Data: data})
}

func fail(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, envelope{Error: &errorBody{Code: code, Message: msg}})
}

// failErr maps an error to a status: credential problems become 401, the
// rest 502 (AWS) unless the caller already classified them.
func failErr(w http.ResponseWriter, err error) {
	if errors.Is(err, awsx.ErrNotConfigured) {
		fail(w, http.StatusConflict, CodeNotConfigured, err.Error())
		return
	}
	if errors.Is(err, awsx.ErrRoleNotChosen) {
		fail(w, http.StatusConflict, CodeRoleNotChosen, err.Error())
		return
	}
	if errors.Is(err, awsx.ErrCredentials) {
		fail(w, http.StatusUnauthorized, CodeCredentials, err.Error())
		return
	}
	slog.Error("request failed", "err", err)
	fail(w, http.StatusBadGateway, CodeUpstream, err.Error())
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, "invalid request body: "+err.Error())
		return false
	}
	return true
}
