package bitbucket

import (
	"context"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

const widgetsPath = "/2.0/repositories/acme/widgets"

var widgetsRepo = ports.SCMRepo{Provider: "bitbucket", Host: "bitbucket.org", Owner: "acme", Name: "widgets", Repo: "acme/widgets"}

const branchPR = `{
  "id": 7,
  "state": "OPEN",
  "title": "Add widget",
  "author": {"nickname": "ann"},
  "links": {"html": {"href": "https://bitbucket.org/acme/widgets/pull-requests/7"}},
  "source": {"branch": {"name": "feature/x"}, "commit": {"hash": "aaaa"}, "repository": {"full_name": "acme/widgets"}},
  "destination": {"branch": {"name": "main"}, "commit": {"hash": "bbbb"}, "repository": {"full_name": "acme/widgets"}}
}`

func TestListOpenPRsByBranchReturnsMatchingOpenPRs(t *testing.T) {
	f, p := newFake(t, map[string]route{
		widgetsPath + "/pullrequests": ok(`{"values":[` + branchPR + `]}`),
	})

	prs, err := p.ListOpenPRsByBranch(context.Background(), widgetsRepo, "feature/x")
	if err != nil {
		t.Fatal(err)
	}
	if len(prs) != 1 {
		t.Fatalf("prs = %+v, want one", prs)
	}
	got := prs[0]
	if got.Number != 7 || got.URL != "https://bitbucket.org/acme/widgets/pull-requests/7" || got.SourceBranch != "feature/x" {
		t.Fatalf("pr = %+v", got)
	}
	if got.HeadRepo != "acme/widgets" || got.BaseRepo != "acme/widgets" || got.Author != "ann" {
		t.Fatalf("pr repos/author = %+v", got)
	}
	req := f.request(widgetsPath + "/pullrequests")
	if req == nil {
		t.Fatal("pull request list was never requested")
	}
	q := req.URL.Query()
	if q.Get("state") != "OPEN" || q.Get("q") != `source.branch.name="feature/x"` {
		t.Fatalf("query = %v, want state=OPEN and a source.branch.name filter", q)
	}
}

func TestListOpenPRsByBranchEscapesTheBranchName(t *testing.T) {
	f, p := newFake(t, map[string]route{
		widgetsPath + "/pullrequests": ok(`{"values":[]}`),
	})

	prs, err := p.ListOpenPRsByBranch(context.Background(), widgetsRepo, `feature/"x"\y`)
	if err != nil || len(prs) != 0 {
		t.Fatalf("prs = %+v, err = %v, want an empty result", prs, err)
	}
	got := f.request(widgetsPath + "/pullrequests").URL.Query().Get("q")
	if want := `source.branch.name="feature/\"x\"\\y"`; got != want {
		t.Fatalf("q = %q, want %q", got, want)
	}
}
