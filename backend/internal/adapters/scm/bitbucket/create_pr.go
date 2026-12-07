package bitbucket

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

var _ ports.SCMPRCreator = (*Provider)(nil)

// unauthorizedHint tells the user what to check when Bitbucket rejects the login.
const unauthorizedHint = "check that AO_BITBUCKET_USERNAME is the Atlassian account email and the API token is valid"

// forbiddenHint tells the user which API token scope opening a pull request needs.
const forbiddenHint = "the API token may lack the write:pullrequest:bitbucket scope or write access to the repository"

type bbCreatedPullRequest struct {
	ID    int `json:"id"`
	Links struct {
		HTML struct {
			Href string `json:"href"`
		} `json:"html"`
	} `json:"links"`
}

// CreatePullRequest opens a pull request from request.Head. When request.Base
// is empty the destination is omitted and Bitbucket targets the repository's
// main branch. The source branch is kept open after a merge.
func (p *Provider) CreatePullRequest(ctx context.Context, request ports.SCMPRCreateRequest) (ports.SCMPRCreateResult, error) {
	if p == nil || p.client == nil {
		return ports.SCMPRCreateResult{}, errors.New("bitbucket scm: pull request creator is not configured")
	}
	if strings.TrimSpace(request.Repo.Owner) == "" || strings.TrimSpace(request.Repo.Name) == "" {
		return ports.SCMPRCreateResult{}, errors.New("bitbucket scm: invalid repository owner/name")
	}
	head := strings.TrimSpace(request.Head)
	if head == "" {
		return ports.SCMPRCreateResult{}, errors.New("bitbucket scm: source branch is required")
	}
	if strings.TrimSpace(request.Title) == "" {
		return ports.SCMPRCreateResult{}, errors.New("bitbucket scm: pull request title is required")
	}
	payload := map[string]any{
		"title":               request.Title,
		"description":         request.Body,
		"source":              map[string]any{"branch": map[string]string{"name": head}},
		"close_source_branch": false,
	}
	if base := strings.TrimSpace(request.Base); base != "" {
		payload["destination"] = map[string]any{"branch": map[string]string{"name": base}}
	}
	var created bbCreatedPullRequest
	if _, err := p.client.do(ctx, http.MethodPost, repoAPIPath(request.Repo)+"/pullrequests", nil, payload, &created); err != nil {
		return ports.SCMPRCreateResult{}, createError(err)
	}
	if created.ID <= 0 || created.Links.HTML.Href == "" {
		return ports.SCMPRCreateResult{}, errors.New("bitbucket scm: create pull request response has no id or link")
	}
	return ports.SCMPRCreateResult{Number: created.ID, URL: created.Links.HTML.Href}, nil
}

// createError classifies a failed create call and surfaces Bitbucket's own
// message: 401 is ErrSCMUnauthorized, 403 ErrSCMForbidden (with the scope hint),
// 404 ErrSCMNotFound, and 400, 409 and 422 ErrSCMRejected.
func createError(err error) error {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return err
	}
	msg := apiMessage(apiErr.Body)
	switch apiErr.Status {
	case http.StatusUnauthorized:
		return &ports.SCMMessageError{Kind: ports.ErrSCMUnauthorized, Message: strings.TrimSpace(msg + " (" + unauthorizedHint + ")")}
	case http.StatusForbidden:
		return &ports.SCMMessageError{Kind: ports.ErrSCMForbidden, Message: strings.TrimSpace(msg + " (" + forbiddenHint + ")")}
	case http.StatusNotFound:
		return &ports.SCMMessageError{Kind: ports.ErrSCMNotFound, Message: msg}
	case http.StatusBadRequest, http.StatusConflict, http.StatusUnprocessableEntity:
		return &ports.SCMMessageError{Kind: ports.ErrSCMRejected, Message: msg}
	}
	return fmt.Errorf("bitbucket scm: create pull request: %w", err)
}

// apiMessage extracts error.message from a Bitbucket error body and appends
// error.fields (which field failed and why), falling back to the raw body.
func apiMessage(body string) string {
	var parsed struct {
		Error struct {
			Message string          `json:"message"`
			Fields  json.RawMessage `json:"fields"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(body), &parsed) != nil || strings.TrimSpace(parsed.Error.Message) == "" {
		return body
	}
	msg := strings.TrimSpace(parsed.Error.Message)
	if fields := strings.TrimSpace(string(parsed.Error.Fields)); fields != "" && fields != "null" && fields != "{}" {
		msg += " (fields: " + fields + ")"
	}
	return msg
}
