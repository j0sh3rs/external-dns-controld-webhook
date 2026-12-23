package main

import (
	"context"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setEnv sets a complete, valid configuration on ephemeral ports, then applies overrides.
func setEnv(t *testing.T, overrides map[string]string) {
	t.Helper()
	env := map[string]string{
		"CONTROLD_API_TOKEN":        "token",
		"CONTROLD_API_URL":          "http://127.0.0.1:1",
		"CONTROLD_PROFILES":         "",
		"CONTROLD_DEFAULT_PROFILES": "",
		"CONTROLD_OWNER_COMMENT":    "",
		"CONTROLD_DOMAIN_FILTER":    "",
		"HEALTH_LISTEN":             "127.0.0.1:0",
		"WEBHOOK_LISTEN":            "127.0.0.1:0",
	}
	for k, v := range overrides {
		env[k] = v
	}
	for k, v := range env {
		t.Setenv(k, v)
	}
}

func TestRunRejectsBadConfig(t *testing.T) {
	for name, c := range map[string]struct {
		env  map[string]string
		want string
	}{
		"no token":         {map[string]string{"CONTROLD_API_TOKEN": ""}, "CONTROLD_API_TOKEN"},
		"cleartext URL":    {map[string]string{"CONTROLD_API_URL": "http://api.example.com"}, "https"},
		"unlisted default": {map[string]string{"CONTROLD_PROFILES": "p1", "CONTROLD_DEFAULT_PROFILES": "p2"}, "p2"},
	} {
		t.Run(name, func(t *testing.T) {
			setEnv(t, c.env)
			assert.ErrorContains(t, run(context.Background()), c.want)
		})
	}
}

func TestRunStopsCleanlyWhenCancelled(t *testing.T) {
	setEnv(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	assert.NoError(t, run(ctx))
}

func TestRunReportsListenerFailure(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })
	for _, key := range []string{"HEALTH_LISTEN", "WEBHOOK_LISTEN"} {
		t.Run(key, func(t *testing.T) {
			setEnv(t, map[string]string{key: l.Addr().String()})
			assert.ErrorContains(t, run(context.Background()), "address already in use")
		})
	}
}
