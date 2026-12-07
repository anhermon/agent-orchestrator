package controllers_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	prsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/pr"
)

type fakePRCreator struct {
	result prsvc.CreateResult
	err    error
	req    prsvc.CreateRequest
	calls  int
}

func (f *fakePRCreator) Create(_ context.Context, req prsvc.CreateRequest) (prsvc.CreateResult, error) {
	f.calls++
	f.req = req
	return f.result, f.err
}

func newPRCreateTestServer(t *testing.T, creator prsvc.Creator) *httptest.Server {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(httpd.NewRouterWithControl(config.Config{}, log, nil, httpd.APIDeps{PRCreate: creator}, httpd.ControlDeps{}))
	t.Cleanup(srv.Close)
	return srv
}

const validCreateBody = `{"repoUrl":"git@bitbucket.org:acme/widgets.git","head":"feature/x","title":"Add x","body":"Why","base":"develop"}`

func TestPRsRoutes_Create_201(t *testing.T) {
	svc := &fakePRCreator{result: prsvc.CreateResult{Number: 12, URL: "https://bitbucket.org/acme/widgets/pull-requests/12"}}
	srv := newPRCreateTestServer(t, svc)
	body, status, _ := doRequest(t, srv, "POST", "/api/v1/prs", validCreateBody)
	if status != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body=%s", status, body)
	}
	var resp struct {
		PRNumber int    `json:"prNumber"`
		URL      string `json:"url"`
	}
	mustJSON(t, body, &resp)
	if resp.PRNumber != 12 || resp.URL != svc.result.URL {
		t.Fatalf("response = %+v", resp)
	}
	want := prsvc.CreateRequest{RepoURL: "git@bitbucket.org:acme/widgets.git", Head: "feature/x", Base: "develop", Title: "Add x", Body: "Why"}
	if svc.req != want {
		t.Fatalf("request = %+v, want %+v", svc.req, want)
	}
}

func TestPRsRoutes_Create_NilCreatorReturns501(t *testing.T) {
	srv := newPRCreateTestServer(t, nil)
	body, status, _ := doRequest(t, srv, "POST", "/api/v1/prs", validCreateBody)
	assertErrorCode(t, body, status, http.StatusNotImplemented, "NOT_IMPLEMENTED")
}

func TestPRsRoutes_Create_Validation(t *testing.T) {
	svc := &fakePRCreator{}
	srv := newPRCreateTestServer(t, svc)
	for name, tc := range map[string]struct{ body, code string }{
		"bad json":   {`{`, "INVALID_JSON"},
		"no repo":    {`{"head":"b","title":"t"}`, "INVALID_PR"},
		"no head":    {`{"repoUrl":"u","title":"t"}`, "INVALID_PR"},
		"blank head": {`{"repoUrl":"u","head":"  ","title":"t"}`, "INVALID_PR"},
		"no title":   {`{"repoUrl":"u","head":"b"}`, "INVALID_PR"},
	} {
		body, status, _ := doRequest(t, srv, "POST", "/api/v1/prs", tc.body)
		assertErrorCode(t, body, status, http.StatusBadRequest, tc.code)
		_ = name
	}
	if svc.calls != 0 {
		t.Fatalf("service called %d times for invalid requests", svc.calls)
	}
}

func TestPRsRoutes_Create_ErrorsCarryProviderMessage(t *testing.T) {
	for name, tc := range map[string]struct {
		kind   error
		sentry error
		status int
		code   string
	}{
		"401": {ports.ErrSCMUnauthorized, prsvc.ErrCreateUnauthorized, http.StatusUnauthorized, "SCM_AUTH_FAILED"},
		"403": {ports.ErrSCMForbidden, prsvc.ErrCreateForbidden, http.StatusForbidden, "SCM_FORBIDDEN"},
		"400": {ports.ErrSCMRejected, prsvc.ErrPRRejected, http.StatusUnprocessableEntity, "PR_ACTION_REJECTED"},
		"404": {ports.ErrSCMNotFound, prsvc.ErrPRNotFound, http.StatusNotFound, "REPOSITORY_NOT_FOUND"},
	} {
		t.Run(name, func(t *testing.T) {
			err := fmt.Errorf("%w: %w", tc.sentry, &ports.SCMMessageError{Kind: tc.kind, Message: "bitbucket says no changes"})
			srv := newPRCreateTestServer(t, &fakePRCreator{err: err})
			body, status, _ := doRequest(t, srv, "POST", "/api/v1/prs", validCreateBody)
			assertErrorCode(t, body, status, tc.status, tc.code)
			if !strings.Contains(string(body), "bitbucket says no changes") {
				t.Fatalf("provider message missing from %s", body)
			}
		})
	}
	srv := newPRCreateTestServer(t, &fakePRCreator{err: fmt.Errorf("%w: nope", prsvc.ErrUnsupported)})
	body, status, _ := doRequest(t, srv, "POST", "/api/v1/prs", validCreateBody)
	assertErrorCode(t, body, status, http.StatusNotImplemented, "SCM_UNSUPPORTED")
}

func TestPRsRoutes_Create_GitHubOriginReturns501WithAdvice(t *testing.T) {
	srv := newPRCreateTestServer(t, prsvc.NewCreateService())
	body, status, _ := doRequest(t, srv, "POST", "/api/v1/prs", `{"repoUrl":"git@github.com:acme/widgets.git","head":"b","title":"t"}`)
	assertErrorCode(t, body, status, http.StatusNotImplemented, "SCM_UNSUPPORTED")
	if !strings.Contains(string(body), "use gh pr create") {
		t.Fatalf("advice missing from %s", body)
	}
}
