package controllers

import (
	"errors"
	"net/http"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apispec"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	prsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/pr"
)

// create opens a pull request with the provider that owns the repository.
func (c *PRsController) create(w http.ResponseWriter, r *http.Request) {
	if c.Creator == nil {
		apispec.NotImplemented(w, r, "POST", "/api/v1/prs")
		return
	}
	var in CreatePRRequest
	if err := decodeJSON(r, &in); err != nil {
		envelope.WriteAPIError(w, r, http.StatusBadRequest, "bad_request", "INVALID_JSON", "Invalid JSON body", nil)
		return
	}
	if strings.TrimSpace(in.RepoURL) == "" || strings.TrimSpace(in.Head) == "" || strings.TrimSpace(in.Title) == "" {
		envelope.WriteAPIError(w, r, http.StatusBadRequest, "bad_request", "INVALID_PR", "Repository URL, head branch and title are required", nil)
		return
	}
	res, err := c.Creator.Create(r.Context(), prsvc.CreateRequest{
		RepoURL: in.RepoURL, Head: in.Head, Base: in.Base, Title: in.Title, Body: in.Body,
	})
	if err != nil {
		writeCreatePRError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusCreated, CreatePRResponse{PRNumber: res.Number, URL: res.URL})
}

// writeCreatePRError maps create failures to envelopes that carry the
// provider's own explanation, which the caller needs to fix the request.
func writeCreatePRError(w http.ResponseWriter, r *http.Request, err error) {
	detail := ""
	var providerErr *ports.SCMMessageError
	if errors.As(err, &providerErr) {
		detail = providerErr.Message
	}
	with := func(base string) string {
		if detail == "" {
			return base
		}
		return base + ": " + detail
	}
	var unsupported *prsvc.CreateUnsupportedError
	switch {
	case errors.As(err, &unsupported):
		envelope.WriteAPIError(w, r, http.StatusNotImplemented, "not_implemented", "SCM_UNSUPPORTED", unsupported.Message, nil)
	case errors.Is(err, prsvc.ErrCreateUnauthorized):
		envelope.WriteAPIError(w, r, http.StatusUnauthorized, "unauthorized", "SCM_AUTH_FAILED", with("The SCM provider rejected the stored credentials"), nil)
	case errors.Is(err, prsvc.ErrCreateForbidden):
		envelope.WriteAPIError(w, r, http.StatusForbidden, "forbidden", "SCM_FORBIDDEN", with("The SCM provider denied access"), nil)
	case errors.Is(err, prsvc.ErrPRRejected):
		envelope.WriteAPIError(w, r, http.StatusUnprocessableEntity, "unprocessable", "PR_ACTION_REJECTED", with("The SCM provider rejected the pull request"), nil)
	case errors.Is(err, prsvc.ErrPRNotFound):
		envelope.WriteAPIError(w, r, http.StatusNotFound, "not_found", "REPOSITORY_NOT_FOUND", with("The SCM provider cannot find the repository"), nil)
	default:
		writePRError(w, r, err)
	}
}
