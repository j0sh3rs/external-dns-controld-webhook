//go:build live

/*
Copyright 2026 j0sh3rs.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package provider

import (
	"context"
	"net/http"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"sigs.k8s.io/external-dns/endpoint"
	"sigs.k8s.io/external-dns/plan"

	"github.com/j0sh3rs/external-dns-controld-webhook/internal/controld"
)

// Run: CONTROLD_LIVE_PROFILE=<pk> CONTROLD_API_TOKEN=... go test -tags live -run TestLive -v ./internal/provider
func TestLive(t *testing.T) {
	profile, token := os.Getenv("CONTROLD_LIVE_PROFILE"), os.Getenv("CONTROLD_API_TOKEN")
	if profile == "" || token == "" {
		t.Skip("live env not set")
	}
	ctx := context.Background()
	c := controld.NewClient("https://api.controld.com", token, &http.Client{})
	p, err := New(c, Config{Profiles: []string{profile}, OwnerComment: "managed by external-dns"})
	require.NoError(t, err)

	const host = "extdns-smoke-test.example.com"
	ep := func(typ, target string) *endpoint.Endpoint {
		e := endpoint.NewEndpoint(host, typ, target)
		e.SetIdentifier = profile
		return e
	}
	// Best-effort: the rule is normally already gone, so an error here is only logged.
	t.Cleanup(func() {
		if err := c.DeleteRule(ctx, profile, host); err != nil {
			t.Logf("cleanup delete: %v", err)
		}
	})

	require.NoError(t, p.ApplyChanges(ctx, &plan.Changes{Create: []*endpoint.Endpoint{ep("A", "192.0.2.1"), ep("AAAA", "2001:db8::1")}}))
	got, err := p.Records(ctx)
	require.NoError(t, err)
	for _, e := range got {
		t.Logf("after create: %s %s %v", e.RecordType, e.DNSName, e.Targets)
	}
	require.Len(t, got, 2)

	require.NoError(t, p.ApplyChanges(ctx, &plan.Changes{UpdateOld: []*endpoint.Endpoint{ep("A", "192.0.2.1")}, UpdateNew: []*endpoint.Endpoint{ep("A", "192.0.2.2")}}))
	got, _ = p.Records(ctx)
	for _, e := range got {
		t.Logf("after update: %s %v", e.RecordType, e.Targets)
	}

	require.NoError(t, p.ApplyChanges(ctx, &plan.Changes{Delete: []*endpoint.Endpoint{ep("A", "192.0.2.2")}}))
	got, _ = p.Records(ctx)
	for _, e := range got {
		t.Logf("after A delete: %s %v", e.RecordType, e.Targets)
	}
	require.Len(t, got, 1, "AAAA must survive A deletion")

	require.NoError(t, p.ApplyChanges(ctx, &plan.Changes{Delete: []*endpoint.Endpoint{ep("AAAA", "2001:db8::1")}}))
	got, err = p.Records(ctx)
	require.NoError(t, err)
	require.Empty(t, got, "rule must be gone after delete")
}

func TestLiveWildcardDelete(t *testing.T) {
	profile, token := os.Getenv("CONTROLD_LIVE_PROFILE"), os.Getenv("CONTROLD_API_TOKEN")
	if profile == "" || token == "" {
		t.Skip("live env not set")
	}
	ctx := context.Background()
	c := controld.NewClient("https://api.controld.com", token, &http.Client{})
	p, err := New(c, Config{Profiles: []string{profile}, OwnerComment: "managed by external-dns"})
	require.NoError(t, err)
	const host = "*.zz-probe.extdns-probe.example.com"
	t.Cleanup(func() { _ = c.DeleteRule(ctx, profile, host) })
	e := endpoint.NewEndpoint(host, "A", "192.0.2.7")
	e.SetIdentifier = profile
	require.NoError(t, p.ApplyChanges(ctx, &plan.Changes{Create: []*endpoint.Endpoint{e}}))
	only := func() []*endpoint.Endpoint {
		all, err := p.Records(ctx)
		require.NoError(t, err)
		var out []*endpoint.Endpoint
		for _, r := range all {
			if r.DNSName == host {
				out = append(out, r)
			}
		}
		return out
	}
	got := only()
	require.Len(t, got, 1)
	require.NoError(t, p.ApplyChanges(ctx, &plan.Changes{Delete: got}))
	require.Empty(t, only(), "wildcard rule must be gone")
}

// TestLiveKeep creates one real rule through the provider and leaves it in place.
// Run with CONTROLD_LIVE_HOST and CONTROLD_LIVE_IP (IPv4) plus the TestLive env.
func TestLiveKeep(t *testing.T) {
	profile, token := os.Getenv("CONTROLD_LIVE_PROFILE"), os.Getenv("CONTROLD_API_TOKEN")
	host, ip := os.Getenv("CONTROLD_LIVE_HOST"), os.Getenv("CONTROLD_LIVE_IP")
	if profile == "" || token == "" || host == "" || ip == "" {
		t.Skip("live env not set")
	}
	p, err := New(controld.NewClient("https://api.controld.com", token, &http.Client{}), Config{Profiles: []string{profile}, OwnerComment: "managed by external-dns"})
	require.NoError(t, err)
	e := endpoint.NewEndpoint(host, "A", ip)
	e.SetIdentifier = profile
	require.NoError(t, p.ApplyChanges(context.Background(), &plan.Changes{Create: []*endpoint.Endpoint{e}}))
}
