package bitbucket

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

var createTestRepo = ports.SCMRepo{Owner: "acme", Name: "widgets"}

func TestCreatePullRequestPostsBodyAndReturnsURL(t *testing.T) {
	var gotPath, gotMethod, gotUser, gotPass, gotType string
	var gotBody map[string]any
	p := newTestProvider(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod, gotType = r.URL.Path, r.Method, r.Header.Get("Content-Type")
		gotUser, gotPass, _ = r.BasicAuth()
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":12,"links":{"html":{"href":"https://bitbucket.org/acme/widgets/pull-requests/12"}}}`))
	}))

	res, err := p.CreatePullRequest(context.Background(), ports.SCMPRCreateRequest{
		Repo: createTestRepo, Head: "feature/x", Base: "develop", Title: "Add x", Body: "Why x",
	})
	if err != nil {
		t.Fatalf("CreatePullRequest: %v", err)
	}
	if res.Number != 12 || res.URL != "https://bitbucket.org/acme/widgets/pull-requests/12" {
		t.Fatalf("result = %+v", res)
	}
	if gotMethod != http.MethodPost || gotPath != "/2.0/repositories/acme/widgets/pullrequests" {
		t.Fatalf("request = %s %s", gotMethod, gotPath)
	}
	if gotUser != testUser || gotPass != testToken {
		t.Fatalf("basic auth = %q/%q, want the configured credentials", gotUser, gotPass)
	}
	if gotType != "application/json" {
		t.Fatalf("content type = %q", gotType)
	}
	want := map[string]any{
		"title":               "Add x",
		"description":         "Why x",
		"source":              map[string]any{"branch": map[string]any{"name": "feature/x"}},
		"destination":         map[string]any{"branch": map[string]any{"name": "develop"}},
		"close_source_branch": false,
	}
	wantJSON, _ := json.Marshal(want)
	gotJSON, _ := json.Marshal(gotBody)
	if string(gotJSON) != string(wantJSON) {
		t.Fatalf("body = %s, want %s", gotJSON, wantJSON)
	}
}

func TestCreatePullRequestOmitsDestinationForDefaultBranch(t *testing.T) {
	var gotBody map[string]any
	p := newTestProvider(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = w.Write([]byte(`{"id":3,"links":{"html":{"href":"https://bitbucket.org/acme/widgets/pull-requests/3"}}}`))
	}))
	if _, err := p.CreatePullRequest(context.Background(), ports.SCMPRCreateRequest{
		Repo: createTestRepo, Head: "feature/x", Title: "Add x",
	}); err != nil {
		t.Fatal(err)
	}
	if _, ok := gotBody["destination"]; ok {
		t.Fatalf("destination sent for an empty base: %v", gotBody)
	}
}

func TestCreatePullRequestErrorMapping(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		body     string
		wantIs   error
		wantText string
	}{
		{"401", http.StatusUnauthorized, `{"type":"error","error":{"message":"Invalid credentials"}}`, ports.ErrSCMUnauthorized, "Invalid credentials (check that AO_BITBUCKET_USERNAME"},
		{"403", http.StatusForbidden, `{"type":"error","error":{"message":"Your credentials lack one or more required privilege scopes.","detail":{"required":["pullrequest:write"]}}}`, ports.ErrSCMForbidden, "write:pullrequest:bitbucket"},
		{"400", http.StatusBadRequest, `{"type":"error","error":{"message":"There are no changes to be pulled","fields":{"source":["x"]}}}`, ports.ErrSCMRejected, `There are no changes to be pulled (fields: {"source":["x"]})`},
		{"404", http.StatusNotFound, `{"type":"error","error":{"message":"Repository acme/widgets not found"}}`, ports.ErrSCMNotFound, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := newTestProvider(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			_, err := p.CreatePullRequest(context.Background(), ports.SCMPRCreateRequest{
				Repo: createTestRepo, Head: "feature/x", Title: "Add x",
			})
			if !errors.Is(err, tc.wantIs) {
				t.Fatalf("err = %v, want errors.Is %v", err, tc.wantIs)
			}
			if tc.wantText != "" && !strings.Contains(err.Error(), tc.wantText) {
				t.Fatalf("err = %q, want it to contain %q", err, tc.wantText)
			}
			if strings.Contains(err.Error(), testToken) {
				t.Fatalf("error leaks the token: %v", err)
			}
		})
	}
}

func TestCreatePullRequestValidatesInput(t *testing.T) {
	p := newTestProvider(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("no request expected for invalid input")
	}))
	for name, req := range map[string]ports.SCMPRCreateRequest{
		"no repo":  {Head: "b", Title: "t"},
		"no head":  {Repo: createTestRepo, Title: "t"},
		"no title": {Repo: createTestRepo, Head: "b"},
	} {
		if _, err := p.CreatePullRequest(context.Background(), req); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestCreatePullRequestRejectsResponseWithoutURL(t *testing.T) {
	p := newTestProvider(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":5}`))
	}))
	if _, err := p.CreatePullRequest(context.Background(), ports.SCMPRCreateRequest{Repo: createTestRepo, Head: "b", Title: "t"}); err == nil {
		t.Fatal("want an error when Bitbucket returns no id/link")
	}
}

func TestCreatePullRequestUnclassifiedAndNonJSONBodies(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		isKind error
		text   string
	}{
		{"5xx json", http.StatusInternalServerError, `{"type":"error","error":{"message":"boom"}}`, nil, "create pull request"},
		{"5xx html", http.StatusBadGateway, `<html>bad gateway</html>`, nil, "create pull request"},
		{"403 html", http.StatusForbidden, `<html>denied</html>`, ports.ErrSCMForbidden, "<html>denied</html>"},
		{"400 plain", http.StatusBadRequest, `not json`, ports.ErrSCMRejected, "not json"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := newTestProvider(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			_, err := p.CreatePullRequest(context.Background(), ports.SCMPRCreateRequest{
				Repo: createTestRepo, Head: "feature/x", Title: "Add x",
			})
			if err == nil {
				t.Fatal("want an error")
			}
			for _, sentinel := range []error{ports.ErrSCMUnauthorized, ports.ErrSCMForbidden, ports.ErrSCMNotFound, ports.ErrSCMRejected} {
				if got := errors.Is(err, sentinel); got != (sentinel == tc.isKind) {
					t.Fatalf("errors.Is(err, %v) = %v for %v", sentinel, got, err)
				}
			}
			if !strings.Contains(err.Error(), tc.text) {
				t.Fatalf("err = %q, want it to contain %q", err, tc.text)
			}
		})
	}
}
