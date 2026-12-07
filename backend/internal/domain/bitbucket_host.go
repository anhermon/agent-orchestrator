package domain

import (
	"net"
	"strings"
)

// BitbucketCloudHost is the canonical Bitbucket Cloud host. Every accepted
// alias is normalized to it in identities, PR aliases and PR URLs.
const BitbucketCloudHost = "bitbucket.org"

const (
	bitbucketSSHHost    = "ssh.bitbucket.org"
	bitbucketAltSSHHost = "altssh.bitbucket.org"
)

// IsBitbucketCloudHost reports whether host is Bitbucket Cloud: bitbucket.org
// or one of its SSH-only aliases, ssh.bitbucket.org and altssh.bitbucket.org
// (git's url.<base>.insteadOf rewrites commonly produce the former). The match
// ignores case, a leading user@ and a port; use BitbucketCloudPortAllowed to
// judge the port.
func IsBitbucketCloudHost(host string) bool {
	switch bitbucketHostname(host) {
	case BitbucketCloudHost, bitbucketSSHHost, bitbucketAltSSHHost:
		return true
	}
	return false
}

// BitbucketCloudPortAllowed reports whether port is one Bitbucket Cloud serves
// for the scheme: empty, or the scheme's default port. altssh.bitbucket.org
// serves SSH only on 443 and nowhere else.
func BitbucketCloudPortAllowed(scheme, host, port string) bool {
	if port == "" {
		return true
	}
	if bitbucketHostname(host) == bitbucketAltSSHHost {
		return port == "443"
	}
	return port == map[string]string{"ssh": "22", "http": "80", "https": "443"}[scheme]
}

// bitbucketHostname lower-cases host and drops a user@ prefix and a port.
func bitbucketHostname(host string) string {
	if i := strings.LastIndexByte(host, '@'); i >= 0 {
		host = host[i+1:]
	}
	if hostname, _, err := net.SplitHostPort(host); err == nil {
		host = hostname
	}
	return strings.ToLower(host)
}
