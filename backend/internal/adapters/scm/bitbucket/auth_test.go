package bitbucket

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func clearBitbucketEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		"AO_BITBUCKET_USERNAME", "AO_BITBUCKET_API_TOKEN",
		"BITBUCKET_USERNAME", "BITBUCKET_API_TOKEN",
	} {
		t.Setenv(k, "")
	}
}

func TestEnvCredentialSourcePrecedence(t *testing.T) {
	clearBitbucketEnv(t)
	t.Setenv("BITBUCKET_USERNAME", "plain-user")
	t.Setenv("BITBUCKET_API_TOKEN", "plain-token")
	t.Setenv("AO_BITBUCKET_USERNAME", "ao-user")
	t.Setenv("AO_BITBUCKET_API_TOKEN", "ao-token")

	creds, err := DefaultEnvCredentialSource().Credentials(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if creds.Username != "ao-user" || creds.Token != "ao-token" {
		t.Fatalf("got %+v, want AO_ vars to win", creds)
	}

	t.Setenv("AO_BITBUCKET_USERNAME", "")
	t.Setenv("AO_BITBUCKET_API_TOKEN", "")
	creds, err = DefaultEnvCredentialSource().Credentials(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if creds.Username != "plain-user" || creds.Token != "plain-token" {
		t.Fatalf("got %+v, want fallback to BITBUCKET_ vars", creds)
	}
}

func TestEnvCredentialSourceUsernameWithoutToken(t *testing.T) {
	clearBitbucketEnv(t)
	t.Setenv("AO_BITBUCKET_USERNAME", "ao-user")
	_, err := DefaultEnvCredentialSource().Credentials(context.Background())
	if !errors.Is(err, ErrNoCredentials) {
		t.Fatalf("err=%v, want ErrNoCredentials", err)
	}
}

func TestFallbackCredentialSourceReturnsFirstSuccess(t *testing.T) {
	src := FallbackCredentialSource{
		StaticCredentialSource{},
		nil,
		StaticCredentialSource{Username: "u2", Token: "t2"},
		StaticCredentialSource{Username: "u3", Token: "t3"},
	}
	creds, err := src.Credentials(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if creds.Username != "u2" || creds.Token != "t2" {
		t.Fatalf("got %+v", creds)
	}
}

func TestFallbackCredentialSourceNoneYields(t *testing.T) {
	src := FallbackCredentialSource{StaticCredentialSource{}, StaticCredentialSource{}}
	if _, err := src.Credentials(context.Background()); !errors.Is(err, ErrNoCredentials) {
		t.Fatalf("err=%v, want ErrNoCredentials", err)
	}
}

func TestKeychainCredentialSource(t *testing.T) {
	clearBitbucketEnv(t)
	t.Setenv("BITBUCKET_USERNAME", "kc-user")

	var gotName string
	var gotArgs []string
	src := KeychainCredentialSource{
		Service: "ao-bitbucket",
		run: func(_ context.Context, name string, args ...string) ([]byte, error) {
			gotName, gotArgs = name, args
			return []byte("kc-token\n"), nil
		},
	}
	creds, err := src.Credentials(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if creds.Username != "kc-user" || creds.Token != "kc-token" {
		t.Fatalf("got %+v", creds)
	}
	want := []string{"find-generic-password", "-s", "ao-bitbucket", "-a", "kc-user", "-w"}
	if gotName != "security" || len(gotArgs) != len(want) {
		t.Fatalf("ran %s %v", gotName, gotArgs)
	}
	for i := range want {
		if gotArgs[i] != want[i] {
			t.Fatalf("args=%v want %v", gotArgs, want)
		}
	}
}

func TestKeychainCredentialSourceFailures(t *testing.T) {
	clearBitbucketEnv(t)
	fail := func(context.Context, string, ...string) ([]byte, error) {
		return nil, errors.New("item not found")
	}
	t.Setenv("BITBUCKET_USERNAME", "kc-user")
	if _, err := (KeychainCredentialSource{Service: "ao-bitbucket", run: fail}).Credentials(context.Background()); !errors.Is(err, ErrNoCredentials) {
		t.Fatalf("lookup failure: err=%v, want ErrNoCredentials", err)
	}
}

// keychainAttrs renders the attribute listing `security find-generic-password`
// prints without -w, with the given acct line.
func keychainAttrs(acctLine string) []byte {
	return []byte("keychain: \"/login.keychain-db\"\nclass: \"genp\"\nattributes:\n    " +
		acctLine + "\n    \"svce\"<blob>=\"ao-bitbucket\"\n")
}

// scriptedSecurity fakes the security CLI: attrs answers the discovery call
// (no -w), token answers the token call (-a <account> -w). It records every
// call and fails the test if the discovery call carries -w.
func scriptedSecurity(t *testing.T, attrs []byte, attrsErr error, token string, tokenErr error) (func(context.Context, string, ...string) ([]byte, error), *[][]string) {
	t.Helper()
	var calls [][]string
	return func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name != "security" {
			t.Fatalf("ran %q, want security", name)
		}
		calls = append(calls, args)
		hasW := false
		for _, a := range args {
			if a == "-w" {
				hasW = true
			}
		}
		if !hasW {
			if len(args) != 3 || args[0] != "find-generic-password" || args[1] != "-s" || args[2] != "ao-bitbucket" {
				t.Fatalf("discovery args=%v, want [find-generic-password -s ao-bitbucket]", args)
			}
			return attrs, attrsErr
		}
		want := []string{"find-generic-password", "-s", "ao-bitbucket", "-a", "acme-user", "-w"}
		if !reflect.DeepEqual(args, want) {
			t.Fatalf("token args=%v, want %v", args, want)
		}
		return []byte(token), tokenErr
	}, &calls
}

func clearBitbucketUsernameEnv(t *testing.T) {
	t.Helper()
	t.Setenv("AO_BITBUCKET_USERNAME", "")
	t.Setenv("BITBUCKET_USERNAME", "")
}

func TestKeychainSourceDiscoversTheAccountWhenNoUsernameEnv(t *testing.T) {
	clearBitbucketUsernameEnv(t)
	run, calls := scriptedSecurity(t, keychainAttrs(`"acct"<blob>="acme-user"`), nil, "tok-123\n", nil)
	creds, err := KeychainCredentialSource{Service: "ao-bitbucket", run: run}.Credentials(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if creds.Username != "acme-user" || creds.Token != "tok-123" {
		t.Fatalf("got %+v", creds)
	}
	if len(*calls) != 2 {
		t.Fatalf("calls=%v, want discovery then token lookup", *calls)
	}
}

func TestKeychainSourceDiscoversAHexFormAccount(t *testing.T) {
	clearBitbucketUsernameEnv(t)
	run, _ := scriptedSecurity(t, keychainAttrs(`"acct"<blob>=0x61636D652D75736572  "acme-user"`), nil, "tok-123", nil)
	creds, err := KeychainCredentialSource{Service: "ao-bitbucket", run: run}.Credentials(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if creds.Username != "acme-user" || creds.Token != "tok-123" {
		t.Fatalf("got %+v", creds)
	}
}

func TestKeychainSourceKeepsUsingTheEnvUsernameWhenSet(t *testing.T) {
	clearBitbucketUsernameEnv(t)
	t.Setenv("BITBUCKET_USERNAME", "acme-user")
	var calls [][]string
	src := KeychainCredentialSource{Service: "ao-bitbucket", run: func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string{name}, args...))
		return []byte("tok-123\n"), nil
	}}
	creds, err := src.Credentials(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"security", "find-generic-password", "-s", "ao-bitbucket", "-a", "acme-user", "-w"}}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls=%v, want %v", calls, want)
	}
	if creds.Username != "acme-user" || creds.Token != "tok-123" {
		t.Fatalf("got %+v", creds)
	}
}

func TestKeychainSourceDiscoveryFailuresSkipTheSource(t *testing.T) {
	cases := []struct {
		name     string
		attrs    []byte
		attrsErr error
		token    string
		tokenErr error
	}{
		{name: "item missing", attrsErr: errors.New("item not found")},
		{name: "acct null", attrs: keychainAttrs(`"acct"<blob>=<NULL>`), token: "tok-123"},
		{name: "acct empty", attrs: keychainAttrs(`"acct"<blob>=""`), token: "tok-123"},
		{name: "hex without text", attrs: keychainAttrs(`"acct"<blob>=0x61636D65`), token: "tok-123"},
		{name: "no acct line", attrs: keychainAttrs(`"cdat"<timedate>=0x32303236`), token: "tok-123"},
		{name: "empty token", attrs: keychainAttrs(`"acct"<blob>="acme-user"`), token: " \n"},
		{name: "token lookup denied", attrs: keychainAttrs(`"acct"<blob>="acme-user"`), tokenErr: errors.New("denied")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearBitbucketUsernameEnv(t)
			run, _ := scriptedSecurity(t, tc.attrs, tc.attrsErr, tc.token, tc.tokenErr)
			_, err := KeychainCredentialSource{Service: "ao-bitbucket", run: run}.Credentials(context.Background())
			if !errors.Is(err, ErrNoCredentials) {
				t.Fatalf("err=%v, want ErrNoCredentials", err)
			}
		})
	}
}

func TestSCMCredentialsAvailable(t *testing.T) {
	ctx := context.Background()
	empty, err := NewProvider(ProviderOptions{Credentials: StaticCredentialSource{}})
	if err != nil {
		t.Fatal(err)
	}
	ok, err := empty.SCMCredentialsAvailable(ctx)
	if ok || err != nil {
		t.Fatalf("empty: ok=%v err=%v, want false,nil", ok, err)
	}
	ok, err = newTestProvider(t, nil).SCMCredentialsAvailable(ctx)
	if !ok || err != nil {
		t.Fatalf("static: ok=%v err=%v, want true,nil", ok, err)
	}
	boom := errors.New("boom")
	broken, err := NewProvider(ProviderOptions{Credentials: failingSource{boom}})
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := broken.SCMCredentialsAvailable(ctx); ok || !errors.Is(err, boom) {
		t.Fatalf("broken: ok=%v err=%v, want false,boom", ok, err)
	}
}

type failingSource struct{ err error }

func (f failingSource) Credentials(context.Context) (Credentials, error) {
	return Credentials{}, f.err
}

func TestEnvCredentialSourceDoesNotMixPairs(t *testing.T) {
	clearBitbucketEnv(t)
	t.Setenv("AO_BITBUCKET_USERNAME", "ao-user")
	t.Setenv("BITBUCKET_API_TOKEN", "plain-token")
	_, err := DefaultEnvCredentialSource().Credentials(context.Background())
	if !errors.Is(err, ErrNoCredentials) {
		t.Fatalf("err=%v, want ErrNoCredentials for mixed AO_ user + BITBUCKET_ token", err)
	}

	// A complete lower-precedence pair is still used when the AO_ pair is partial.
	t.Setenv("BITBUCKET_USERNAME", "plain-user")
	creds, err := DefaultEnvCredentialSource().Credentials(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if creds.Username != "plain-user" || creds.Token != "plain-token" {
		t.Fatalf("got %+v, want the BITBUCKET_ pair", creds)
	}
}
