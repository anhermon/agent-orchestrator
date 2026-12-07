package importer

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// resolveImportOriginURL reads the configured remote.origin.url, which git does
// not rewrite through url.<base>.insteadOf, while `git remote get-url origin`
// does. Both forms must identify the same Bitbucket repository.
func TestImportOriginRawAndInsteadOfFormsAgree(t *testing.T) {
	global := filepath.Join(t.TempDir(), "gitconfig")
	cfg := "[url \"ssh://git@ssh.bitbucket.org/\"]\n\tinsteadOf = git@bitbucket.org:\n"
	if err := os.WriteFile(global, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	repo := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q"},
		{"remote", "add", "origin", "git@bitbucket.org:AcmeCorp/demo-repo.git"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	raw := resolveImportOriginURL(repo)
	out, err := exec.Command("git", "-C", repo, "remote", "get-url", "origin").Output()
	if err != nil {
		t.Fatal(err)
	}
	rewritten := strings.TrimSpace(string(out))
	if raw != "git@bitbucket.org:AcmeCorp/demo-repo.git" || rewritten != "ssh://git@ssh.bitbucket.org/AcmeCorp/demo-repo.git" {
		t.Fatalf("raw = %q, rewritten = %q", raw, rewritten)
	}
	want := domain.RepositoryIdentity{Provider: "bitbucket", Host: "bitbucket.org", Namespace: "acmecorp", Name: "demo-repo"}
	for _, remote := range []string{raw, rewritten} {
		id, err := domain.ParseRepositoryIdentity(remote)
		if err != nil || id != want {
			t.Fatalf("%s: id = %+v, err = %v", remote, id, err)
		}
	}
}
