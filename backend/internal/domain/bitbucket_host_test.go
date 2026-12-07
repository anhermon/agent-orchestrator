package domain

import "testing"

func TestIsBitbucketCloudHost(t *testing.T) {
	for host, want := range map[string]bool{
		"bitbucket.org":              true,
		"BitBucket.org":              true,
		"ssh.bitbucket.org":          true,
		"SSH.Bitbucket.ORG":          true,
		"altssh.bitbucket.org":       true,
		"altssh.bitbucket.org:443":   true,
		"git@ssh.bitbucket.org":      true,
		"git@altssh.bitbucket.org":   true,
		"bitbucket.org:443":          true,
		"bitbucket.org.evil.com":     false,
		"evil.bitbucket.org":         false,
		"api.bitbucket.org":          false,
		"bitbucket.org@evil.com":     false,
		"gitlab.com":                 false,
		"git.example.com":            false,
		"":                           false,
		"notbitbucket.org":           false,
		"ssh.bitbucket.org.evil.com": false,
	} {
		if got := IsBitbucketCloudHost(host); got != want {
			t.Errorf("IsBitbucketCloudHost(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestBitbucketCloudPortAllowed(t *testing.T) {
	for _, tc := range []struct {
		scheme, host, port string
		want               bool
	}{
		{"https", "bitbucket.org", "", true},
		{"https", "bitbucket.org", "443", true},
		{"https", "bitbucket.org", "8443", false},
		{"ssh", "bitbucket.org", "22", true},
		{"ssh", "bitbucket.org", "443", false},
		{"ssh", "ssh.bitbucket.org", "22", true},
		{"ssh", "ssh.bitbucket.org", "7999", false},
		{"ssh", "altssh.bitbucket.org", "443", true},
		{"ssh", "ALTSSH.bitbucket.org", "443", true},
		{"ssh", "altssh.bitbucket.org", "22", false},
		{"ssh", "altssh.bitbucket.org", "7999", false},
	} {
		if got := BitbucketCloudPortAllowed(tc.scheme, tc.host, tc.port); got != tc.want {
			t.Errorf("BitbucketCloudPortAllowed(%q, %q, %q) = %v, want %v", tc.scheme, tc.host, tc.port, got, tc.want)
		}
	}
}

func TestRepositoryIdentityBitbucketHostForms(t *testing.T) {
	want := RepositoryIdentity{Provider: "bitbucket", Host: "bitbucket.org", Namespace: "ws", Name: "slug"}
	for _, raw := range []string{
		"https://bitbucket.org/ws/slug",
		"https://bitbucket.org/ws/slug.git",
		"https://user@bitbucket.org/ws/slug.git",
		"git@bitbucket.org:ws/slug.git",
		"ssh://git@bitbucket.org/ws/slug.git",
		"ssh://git@ssh.bitbucket.org/ws/slug.git",
		"ssh://ssh.bitbucket.org/ws/slug.git",
		"ssh://git@ssh.bitbucket.org:22/ws/slug.git",
		"git@ssh.bitbucket.org:ws/slug.git",
		"ssh://git@altssh.bitbucket.org:443/ws/slug.git",
		"https://BitBucket.ORG/WS/Slug.git",
		"ssh://git@SSH.Bitbucket.org/WS/SLUG.git",
		"ssh://git@AltSSH.Bitbucket.org:443/Ws/Slug.git",
		"git@SSH.BITBUCKET.ORG:ws/slug.git",
	} {
		id, err := ParseRepositoryIdentity(raw)
		if err != nil {
			t.Errorf("%s: %v", raw, err)
			continue
		}
		if id != want {
			t.Errorf("%s: id = %+v, want %+v", raw, id, want)
		}
		if got := RepositoryProvider(id.Host); got != "bitbucket" {
			t.Errorf("%s: provider(%q) = %q", raw, id.Host, got)
		}
	}
}

func TestRepositoryIdentityBitbucketHostRejects(t *testing.T) {
	for _, raw := range []string{
		"ssh://git@altssh.bitbucket.org:22/ws/slug.git",
		"ssh://git@altssh.bitbucket.org:7999/ws/slug.git",
		"ssh://git@ssh.bitbucket.org:443/ws/slug.git",
		"ssh://git@ssh.bitbucket.org:7999/ws/slug.git",
		"ssh://git@bitbucket.org:443/ws/slug.git",
		"ssh://git@ssh.bitbucket.org/ws/sub/slug.git",
	} {
		if _, err := ParseRepositoryIdentity(raw); err == nil {
			t.Errorf("%s: want error", raw)
		}
	}
}

func TestRepositoryProviderNonBitbucketStaysGitLab(t *testing.T) {
	for host, want := range map[string]string{
		"gitlab.com":                "gitlab",
		"git.example.com":           "gitlab",
		"git.example.com:8443":      "gitlab",
		"bitbucket.example.com":     "gitlab",
		"ssh.bitbucket.org.evil.io": "gitlab",
		"github.com":                "github",
		"ssh.bitbucket.org":         "bitbucket",
		"altssh.bitbucket.org:443":  "bitbucket",
		"SSH.BITBUCKET.ORG":         "bitbucket",
	} {
		if got := RepositoryProvider(host); got != want {
			t.Errorf("RepositoryProvider(%q) = %q, want %q", host, got, want)
		}
	}
	id, err := ParseRepositoryIdentity("ssh://git@git.example.com/team/repo.git")
	if err != nil || id.Provider != "gitlab" || id.Host != "git.example.com" {
		t.Fatalf("self-hosted id = %+v, err = %v", id, err)
	}
}

func TestParseChangeRequestURLBitbucketAltHosts(t *testing.T) {
	for _, raw := range []string{
		"https://ssh.bitbucket.org/Ws/Slug/pull-requests/9",
		"https://BitBucket.org/ws/slug/pull-requests/9/diff",
	} {
		ref, err := ParseChangeRequestURL(raw)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if ref.URL != "https://bitbucket.org/ws/slug/pull-requests/9" || ref.Host != "bitbucket.org" || ref.Provider != "bitbucket" {
			t.Errorf("%s: ref = %+v", raw, ref)
		}
	}
}

func TestInferTrackerProviderBitbucketAltHostsHaveNoTracker(t *testing.T) {
	for _, raw := range []string{
		"ssh://git@ssh.bitbucket.org/ws/slug.git",
		"ssh://git@altssh.bitbucket.org:443/ws/slug.git",
		"git@ssh.bitbucket.org:ws/slug.git",
	} {
		if got := InferTrackerProvider(raw); got != "" {
			t.Errorf("%s: provider = %q, want empty", raw, got)
		}
	}
	if got := InferTrackerProvider("https://gitlab.com/a/b"); got != TrackerProviderGitLab {
		t.Errorf("gitlab.com provider = %q", got)
	}
}
