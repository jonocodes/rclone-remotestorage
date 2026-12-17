package remotestorage

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config"
	"github.com/rclone/rclone/fs/config/configmap"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runConfig drives Config like rclone's config UI, answering each question
// from answers (keyed by option name) or with its default
func runConfig(t *testing.T, m configmap.Simple, answers map[string]string) {
	t.Helper()
	in := fs.ConfigIn{}
	for range 20 {
		out, err := Config(context.Background(), "test", m, in)
		require.NoError(t, err)
		if out == nil {
			return
		}
		require.Empty(t, out.Error)
		in = fs.ConfigIn{State: out.State}
		if out.Option != nil {
			answer, ok := answers[out.Option.Name]
			if !ok {
				answer = fmt.Sprint(out.Option.Default)
			}
			in.Result = answer
		}
		if out.State == "" {
			return
		}
	}
	t.Fatal("config did not finish")
}

func TestConfigBrowserLogin(t *testing.T) {
	srv := fakeProvider(t)
	old := openURL
	openURL = fakeBrowser(t)
	t.Cleanup(func() { openURL = old })

	host := strings.TrimPrefix(srv.URL, "http://")
	m := configmap.Simple{"user_address": "alice@" + host, "scope": "documents:rw"}
	runConfig(t, m, nil) // config_is_local defaults to yes
	assert.Equal(t, srv.URL+"/storage/alice", m["storage_root"])
	assert.Equal(t, srv.URL+"/oauth/alice", m["auth_url"])
	assert.Equal(t, "minted", m["token"])

	// reconnect: declining to replace keeps the token
	m["token"] = "kept"
	runConfig(t, m, map[string]string{"config_refresh_token": "false"})
	assert.Equal(t, "kept", m["token"])
}

func TestConfigHeadless(t *testing.T) {
	srv := fakeProvider(t)
	host := strings.TrimPrefix(srv.URL, "http://")

	// the browser machine: rclone authorize "remotestorage" <blob>
	old := openURL
	openURL = fakeBrowser(t)
	t.Cleanup(func() { openURL = old })
	authM := configmap.Simple{config.ConfigAuthorize: "true", "user_address": "alice@" + host, "scope": "documents:rw"}
	runConfig(t, authM, nil)
	delete(authM, config.ConfigAuthorize)
	blob, err := authM.Encode()
	require.NoError(t, err)

	// the headless machine: say no to the browser, paste the blob
	m := configmap.Simple{"user_address": "alice@" + host, "scope": "documents:rw"}
	runConfig(t, m, map[string]string{"config_is_local": "false", "config_token": blob})
	assert.Equal(t, "minted", m["token"])
	assert.Equal(t, srv.URL+"/storage/alice", m["storage_root"])

	// ...or paste a bare token
	m = configmap.Simple{"user_address": "alice@" + host}
	runConfig(t, m, map[string]string{"config_is_local": "false", "config_token": " pasted\n"})
	assert.Equal(t, "pasted", m["token"])
}

func TestConfigManual(t *testing.T) {
	m := configmap.Simple{}
	runConfig(t, m, map[string]string{"storage_root": "https://example.com/storage/alice", "token": "tok"})
	assert.Equal(t, "https://example.com/storage/alice", m["storage_root"])
	assert.Equal(t, "tok", m["token"])
	// already configured by hand: the token is kept by default
	runConfig(t, m, map[string]string{"token": "unasked"})
	assert.Equal(t, "tok", m["token"])
	// reconnect: replacing asks for a new token, keeping the storage root
	runConfig(t, m, map[string]string{"config_refresh_token": "true", "token": " new\n"})
	assert.Equal(t, "https://example.com/storage/alice", m["storage_root"])
	assert.Equal(t, "new", m["token"])
}

// "rclone authorize" answers every question with its default, so asking for
// the address it wasn't given would never end
func TestConfigAuthorizeWithoutAddress(t *testing.T) {
	m := configmap.Simple{config.ConfigAuthorize: "true"}
	in := fs.ConfigIn{}
	for range 20 {
		out, err := Config(context.Background(), "test", m, in)
		if err != nil {
			assert.ErrorContains(t, err, "rclone config")
			return
		}
		require.NotNil(t, out)
		in = fs.ConfigIn{State: out.State}
	}
	t.Fatal("config did not finish")
}

// Answers to these are secrets, which rclone only keeps out of its debug
// log if the question says so
func TestConfigTokenQuestionsAreSensitive(t *testing.T) {
	for state, m := range map[string]configmap.Simple{
		"manual-token": {},
		"islocal":      {"user_address": "alice@example.com"},
	} {
		out, err := Config(context.Background(), "test", m, fs.ConfigIn{State: state, Result: "false"})
		require.NoError(t, err, state)
		require.NotNil(t, out.Option, state)
		assert.True(t, out.Option.Sensitive, state)
	}
}
