package bitbucket

import "testing"

func TestParseRepository(t *testing.T) {
	p := newTestProvider(t, nil)
	cases := []struct {
		remote   string
		ok       bool
		owner    string
		fullName string
	}{
		{"git@bitbucket.org:acmecorp/demo-repo.git", true, "acmecorp", "acmecorp/demo-repo"},
		{"git@bitbucket.org:AcmeCorp/demo-repo", true, "acmecorp", "acmecorp/demo-repo"},
		{"ssh://git@bitbucket.org/acmecorp/demo-repo.git", true, "acmecorp", "acmecorp/demo-repo"},
		{"https://alice@bitbucket.org/acmecorp/demo-repo.git", true, "acmecorp", "acmecorp/demo-repo"},
		{"https://bitbucket.org/acmecorp/demo-repo/", true, "acmecorp", "acmecorp/demo-repo"},
		{"https://BitBucket.org/AcmeCorp/Demo-Repo.git/", true, "acmecorp", "acmecorp/demo-repo"},
		{"https://bitbucket.org.evil.com/acmecorp/demo-repo.git", false, "", ""},
		{"https://bitbucket.org@evil.com/acmecorp/demo-repo.git", false, "", ""},
		{"git@evil.com:bitbucket.org/demo-repo.git", false, "", ""},
		{"git@github.com:someone/x.git", false, "", ""},
		{"https://gitlab.com/a/b.git", false, "", ""},
		{"https://bitbucket.org/acmecorp", false, "", ""},
		{"https://bitbucket.org/acmecorp/demo-repo/extra", false, "", ""},
		{"https://bitbucket.org/acmecorp/.git", false, "", ""},
		{"", false, "", ""},
		{`C:\x`, false, "", ""},
		{"ssh://git@bitbucket.org:7999/acmecorp/demo-repo.git", false, "", ""},
		{"ssh://git@bitbucket.org:22/acmecorp/demo-repo.git", true, "acmecorp", "acmecorp/demo-repo"},
		{"https://bitbucket.org:8443/acmecorp/demo-repo.git", false, "", ""},
		{"https://bitbucket.org:443/acmecorp/demo-repo.git", true, "acmecorp", "acmecorp/demo-repo"},
		{"bitbucket.org:acmecorp/demo-repo.git", true, "acmecorp", "acmecorp/demo-repo"},
		{"https://bitbucket.org/acmecorp/demo-repo.git?foo=bar", true, "acmecorp", "acmecorp/demo-repo"},
		{"https://bitbucket.org/acmecorp/demo-repo#readme", true, "acmecorp", "acmecorp/demo-repo"},
		{"  git@bitbucket.org:acmecorp/demo-repo.git\n", true, "acmecorp", "acmecorp/demo-repo"},
		{"ftp://bitbucket.org/acmecorp/demo-repo.git", false, "", ""},
		{"ssh://git@ssh.bitbucket.org/acmecorp/demo-repo.git", true, "acmecorp", "acmecorp/demo-repo"},
		{"ssh://ssh.bitbucket.org/acmecorp/demo-repo.git", true, "acmecorp", "acmecorp/demo-repo"},
		{"ssh://git@SSH.BitBucket.org:22/AcmeCorp/Demo-Repo.git", true, "acmecorp", "acmecorp/demo-repo"},
		{"git@ssh.bitbucket.org:acmecorp/demo-repo.git", true, "acmecorp", "acmecorp/demo-repo"},
		{"ssh://git@altssh.bitbucket.org:443/acmecorp/demo-repo.git", true, "acmecorp", "acmecorp/demo-repo"},
		{"ssh://git@AltSSH.Bitbucket.org:443/AcmeCorp/demo-repo.git", true, "acmecorp", "acmecorp/demo-repo"},
		{"ssh://git@altssh.bitbucket.org:22/acmecorp/demo-repo.git", false, "", ""},
		{"ssh://git@altssh.bitbucket.org:7999/acmecorp/demo-repo.git", false, "", ""},
		{"ssh://git@ssh.bitbucket.org:443/acmecorp/demo-repo.git", false, "", ""},
		{"ssh://git@ssh.bitbucket.org:7999/acmecorp/demo-repo.git", false, "", ""},
		{"https://ssh.bitbucket.org.evil.com/acmecorp/demo-repo.git", false, "", ""},
		{"git@evil.com:ssh.bitbucket.org/demo-repo.git", false, "", ""},
		{"ssh://git@git.example.com/acmecorp/demo-repo.git", false, "", ""},
	}
	for _, c := range cases {
		t.Run(c.remote, func(t *testing.T) {
			repo, ok := p.ParseRepository(c.remote)
			if ok != c.ok {
				t.Fatalf("ok=%v want %v", ok, c.ok)
			}
			if !ok {
				return
			}
			if repo.Provider != "bitbucket" || repo.Host != "bitbucket.org" ||
				repo.Owner != c.owner || repo.Repo != c.fullName ||
				repo.Name != c.fullName[len(c.owner)+1:] {
				t.Fatalf("got %+v", repo)
			}
		})
	}
}
