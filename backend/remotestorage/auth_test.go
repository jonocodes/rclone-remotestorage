package remotestorage

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/jonocodes/rclone-remotestorage/backend/remotestorage/api"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Logins in tests listen on any free port, so they don't need rclone's
// OAuth port to be free
func init() { loginAddr = "127.0.0.1:0" }

func TestParseLinks(t *testing.T) {
	for name, tc := range map[string]struct {
		links   string
		root    string
		auth    string
		version string
	}{
		"draft rel and properties": {
			links:   `[{"rel":"http://tools.ietf.org/id/draft-dejong-remotestorage","href":"https://s.example/alice","properties":{"http://remotestorage.io/spec/version":"draft-dejong-remotestorage-13","http://tools.ietf.org/html/rfc6749#section-4.2":"https://example/rs/oauth/alice"}}]`,
			root:    "https://s.example/alice",
			auth:    "https://example/rs/oauth/alice",
			version: "draft-dejong-remotestorage-13",
		},
		"legacy rel, auth-endpoint, version from type": {
			links:   `[{"rel":"lrdd","href":"x"},{"rel":"remoteStorage","href":"https://s.example/bob","type":"draft-dejong-remotestorage-03","properties":{"auth-endpoint":"https://example/oauth/bob"}}]`,
			root:    "https://s.example/bob",
			auth:    "https://example/oauth/bob",
			version: "draft-dejong-remotestorage-03",
		},
	} {
		t.Run(name, func(t *testing.T) {
			var links []api.Link
			require.NoError(t, json.Unmarshal([]byte(tc.links), &links))
			d, err := parseLinks(links)
			require.NoError(t, err)
			assert.Equal(t, tc.root, d.StorageRoot)
			assert.Equal(t, tc.auth, d.AuthURL)
			assert.Equal(t, tc.version, d.Version)
		})
	}
	_, err := parseLinks([]api.Link{{Rel: "remotestorage", Href: "https://s.example/x"}})
	assert.Error(t, err, "no auth endpoint")
}

// The token goes to the storage root and the password to the auth endpoint,
// and the auth URL is handed to the OS to open, so WebFinger may only name
// https URLs (or http ones on this machine, for local test servers)
func TestParseLinksRejectsUnsafeURLs(t *testing.T) {
	link := func(root, auth string) []api.Link {
		return []api.Link{{Rel: relDraft, Href: root, Properties: map[string]any{propImplicit: auth}}}
	}
	for name, links := range map[string][]api.Link{
		"cleartext storage root": link("http://s.example/alice", "https://example/oauth/alice"),
		"cleartext auth url":     link("https://s.example/alice", "http://example/oauth/alice"),
		"auth url not a web url": link("https://s.example/alice", "file:///usr/bin/thing"),
		"storage root no host":   link("https:///alice", "https://example/oauth/alice"),
	} {
		_, err := parseLinks(links)
		assert.ErrorContains(t, err, "https", name)
	}
	_, err := parseLinks(link("http://127.0.0.1:8000/storage/alice", "http://localhost:8000/oauth/alice"))
	assert.NoError(t, err, "local test server")
}

func TestParseFragment(t *testing.T) {
	assert.Equal(t, "tok", parseFragment("access_token=tok&token_type=bearer&state=s1", "s1").token)
	assert.ErrorIs(t, parseFragment("access_token=tok&state=other", "s1").err, errWrongState)
	assert.ErrorIs(t, parseFragment("error=access_denied", "s1").err, errWrongState)
	assert.ErrorContains(t, parseFragment("error=access_denied&error_description=nope&state=s1", "s1").err, "access_denied")
	assert.ErrorContains(t, parseFragment("state=s1", "s1").err, "no access_token")
}

func TestIsLoopbackHost(t *testing.T) {
	for host, want := range map[string]bool{
		"127.0.0.1:18001": true, "localhost": true, "[::1]:80": true,
		"5apps.com": false, "10.0.0.1:80": false,
	} {
		assert.Equal(t, want, isLoopbackHost(host), host)
	}
}

// fakeProvider serves WebFinger and an OAuth endpoint which grants at once
// (as if the user approved), redirecting with the token in the fragment
func fakeProvider(t *testing.T) *httptest.Server {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/webfinger":
			assert.Equal(t, "acct:alice@"+r.Host, r.URL.Query().Get("resource"))
			_, _ = io.WriteString(w, `{"links":[{"rel":"http://tools.ietf.org/id/draft-dejong-remotestorage","href":"`+srv.URL+`/storage/alice","properties":{"http://remotestorage.io/spec/version":"draft-dejong-remotestorage-22","http://tools.ietf.org/html/rfc6749#section-4.2":"`+srv.URL+`/oauth/alice"}}]}`)
		case "/oauth/alice":
			q := r.URL.Query()
			assert.Equal(t, "token", q.Get("response_type"))
			assert.Equal(t, "documents:rw", q.Get("scope"))
			cid, rdr := q.Get("client_id"), q.Get("redirect_uri")
			assert.Equal(t, cid+"/", rdr, "redirect_uri must be client_id origin plus /")
			http.Redirect(w, r, rdr+"#access_token=minted&token_type=bearer&state="+url.QueryEscape(q.Get("state")), http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// fakeBrowser does what a browser plus loginPage's JS do: follow the auth
// URL to the redirect, then POST the fragment back to the loopback origin
func fakeBrowser(t *testing.T) func(string) error {
	return func(authURL string) error {
		go func() {
			client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			resp, err := client.Get(authURL)
			if !assert.NoError(t, err) {
				return
			}
			_ = resp.Body.Close()
			loc, err := url.Parse(resp.Header.Get("Location"))
			if !assert.NoError(t, err) {
				return
			}
			page, err := http.Get(loc.Scheme + "://" + loc.Host + "/")
			if assert.NoError(t, err) {
				b, _ := io.ReadAll(page.Body)
				_ = page.Body.Close()
				assert.Contains(t, string(b), "location.hash")
			}
			resp, err = http.Post(loc.Scheme+"://"+loc.Host+"/fragment", "application/x-www-form-urlencoded", strings.NewReader(loc.Fragment))
			if assert.NoError(t, err) {
				_ = resp.Body.Close()
				assert.Equal(t, http.StatusOK, resp.StatusCode)
			}
		}()
		return nil
	}
}

// The loopback origin is the client_id, so a login on another port would be
// a different app to the server: fail like oauthutil instead
func TestLoginPortTaken(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = ln.Close() }()
	old := loginAddr
	loginAddr = ln.Addr().String()
	defer func() { loginAddr = old }()
	_, err = startLogin("https://example.com/oauth", "*:rw")
	assert.ErrorContains(t, err, loginAddr)
}

// The auth URL is handed to the OS to open, which would run a file: or
// custom-scheme URL as happily as a web one
func TestLoginRejectsNonWebAuthURL(t *testing.T) {
	for _, authURL := range []string{"file:///usr/bin/thing", "javascript:alert(1)", "example.com/oauth", ""} {
		_, err := startLogin(authURL, "*:rw")
		assert.ErrorContains(t, err, "http(s) URL", authURL)
	}
}

// Any web page open in the browser can post to the loopback listener, so
// only a response carrying this login's state may finish (or fail) it
func TestLoginIgnoresResponseWithWrongState(t *testing.T) {
	lr, err := startLogin("https://example.com/oauth", "*:rw")
	require.NoError(t, err)
	u, err := url.Parse(lr.authURL)
	require.NoError(t, err)
	origin, state := u.Query().Get("client_id"), u.Query().Get("state")
	post := func(fragment string) int {
		resp, err := http.Post(origin+"/fragment", "application/x-www-form-urlencoded", strings.NewReader(fragment))
		require.NoError(t, err)
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	assert.Equal(t, http.StatusBadRequest, post("error=access_denied"))
	assert.Equal(t, http.StatusBadRequest, post("access_token=forged&state=guess"))
	assert.Equal(t, http.StatusOK, post("access_token=real&state="+state))
	token, err := lr.Wait(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "real", token)
}
