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
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/external-dns/endpoint"
	"sigs.k8s.io/external-dns/plan"
	"sigs.k8s.io/external-dns/source/annotations"
)

const marker = "managed by external-dns"

func newProvider(t *testing.T, m *mockControlD, cfg Config) *Provider {
	cfg.OwnerComment = marker
	p, err := New(m.client(), cfg)
	require.NoError(t, err)
	return p
}

func owned(via, viaV6 string) mockRule {
	return mockRule{Do: 2, Status: 1, Via: via, ViaV6: viaV6, Comment: marker}
}

func withProfiles(ep *endpoint.Endpoint, profiles string) *endpoint.Endpoint {
	return ep.WithProviderSpecific(ProfilesProperty, profiles)
}

func create(eps ...*endpoint.Endpoint) *plan.Changes { return &plan.Changes{Create: eps} }

func profEp(profile, name, typ, target string) *endpoint.Endpoint {
	e := endpoint.NewEndpoint(name, typ, target)
	e.SetIdentifier = profile
	return e
}

func TestNewRejectsBadOwnerComment(t *testing.T) {
	for _, c := range []string{"", string(make([]byte, 65))} {
		_, err := New(newMock(t).client(), Config{OwnerComment: c})
		require.Error(t, err)
	}
}

func TestAdjustEndpointsExpandsPerProfile(t *testing.T) {
	p := newProvider(t, newMock(t), Config{DefaultProfiles: []string{"def"}, Profiles: []string{"p1", "p2", "def"}})
	in := []*endpoint.Endpoint{
		withProfiles(endpoint.NewEndpointWithTTL("a.example.com", "A", 300, "1.2.3.4"), "p1, p2"),
		endpoint.NewEndpoint("b.example.com", "A", "5.6.7.8", "9.9.9.9"),
		endpoint.NewEndpoint("txt.example.com", "TXT", "owner"),
		// Another webhook's annotation on the same resource is not ours to judge.
		endpoint.NewEndpoint("d.example.com", "A", "1.1.1.1").WithProviderSpecific("webhook/unifi-thing", "x"),
	}
	out, err := p.AdjustEndpoints(in)
	require.NoError(t, err)

	type row struct{ name, set, target string }
	var got []row
	for _, ep := range out {
		got = append(got, row{ep.DNSName, ep.SetIdentifier, ep.Targets[0]})
		assert.Equal(t, endpoint.TTL(0), ep.RecordTTL, "TTL is not representable and must not cause plan diffs")
		assert.Len(t, ep.Targets, 1)
	}
	assert.Equal(t, []row{
		{"a.example.com", "p1", "1.2.3.4"},
		{"a.example.com", "p2", "1.2.3.4"},
		{"b.example.com", "def", "5.6.7.8"},
		{"d.example.com", "def", "1.1.1.1"},
	}, got)
}

// Skipping a mistyped endpoint would delete its record and falling back to the
// defaults would publish it elsewhere, so the whole call must fail.
func TestAdjustEndpointsRefusesBadDesignators(t *testing.T) {
	p := newProvider(t, newMock(t), Config{DefaultProfiles: []string{"p1"}, Profiles: []string{"p1"}})
	good := endpoint.NewEndpoint("ok.example.com", "A", "1.1.1.1")
	for name, bad := range map[string]*endpoint.Endpoint{
		"unlisted profile": withProfiles(endpoint.NewEndpoint("a.example.com", "A", "1.1.1.1"), "p1,p1x"),
		"empty list":       withProfiles(endpoint.NewEndpoint("a.example.com", "A", "1.1.1.1"), " , "),
		"misspelled name":  endpoint.NewEndpoint("a.example.com", "A", "1.1.1.1").WithProviderSpecific("webhook/controld-profile", "p1"),
	} {
		t.Run(name, func(t *testing.T) {
			out, err := p.AdjustEndpoints([]*endpoint.Endpoint{good, bad})
			require.ErrorContains(t, err, "a.example.com")
			assert.Empty(t, out)
		})
	}
}

func TestNewRejectsUnlistedDefaultProfile(t *testing.T) {
	_, err := New(newMock(t).client(), Config{OwnerComment: marker, Profiles: []string{"p1"}, DefaultProfiles: []string{"p2"}})
	require.ErrorContains(t, err, "p2")
}

// Feeds the annotation through ExternalDNS's own source-side mapping so a prefix
// mismatch (silently ignored annotation) fails here instead of in a cluster.
func TestProfileAnnotationReachesProvider(t *testing.T) {
	// The key the docs and examples tell users to set.
	const documented = "external-dns.kubernetes.io/webhook-controld-profiles"
	props, _ := annotations.ProviderSpecificAnnotations(map[string]string{documented: "abc1234x,def5678y"})
	ep := endpoint.NewEndpoint("app.example.com", endpoint.RecordTypeA, "10.0.0.20")
	ep.ProviderSpecific = props

	p := newProvider(t, newMock(t, "abc1234x", "def5678y"), Config{DefaultProfiles: []string{"zzz"}})
	got, err := p.AdjustEndpoints([]*endpoint.Endpoint{ep})
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.ElementsMatch(t, []string{"abc1234x", "def5678y"}, []string{got[0].SetIdentifier, got[1].SetIdentifier})
}

func TestAdjustEndpointsSkipsWithoutProfile(t *testing.T) {
	p := newProvider(t, newMock(t), Config{})
	out, err := p.AdjustEndpoints([]*endpoint.Endpoint{endpoint.NewEndpoint("a.example.com", "A", "1.2.3.4")})
	require.NoError(t, err)
	assert.Empty(t, out)
}

func TestCreateWritesOwnedRootRulesPerProfile(t *testing.T) {
	m := newMock(t, "p1", "p2")
	p := newProvider(t, m, Config{})
	eps, err := p.AdjustEndpoints([]*endpoint.Endpoint{
		withProfiles(endpoint.NewEndpoint("app.example.com", "A", "10.0.0.1"), "p1,p2"),
		withProfiles(endpoint.NewEndpoint("app.example.com", "AAAA", "fd00::1"), "p1"),
	})
	require.NoError(t, err)
	require.NoError(t, p.ApplyChanges(context.Background(), create(eps...)))

	assert.Equal(t, owned("10.0.0.1", "fd00::1"), m.profiles["p1"].rules["app.example.com"])
	assert.Equal(t, owned("10.0.0.1", ""), m.profiles["p2"].rules["app.example.com"])

	var post recorded
	for _, w := range m.writes() {
		if w.Method == http.MethodPost && w.Path == "/profiles/p1/rules" {
			post = w
		}
	}
	assert.Equal(t, []string{"app.example.com"}, post.Form["hostnames[]"])
	assert.Equal(t, "2", post.Form.Get("do"))
	assert.Equal(t, "1", post.Form.Get("status"))
	assert.Equal(t, "0", post.Form.Get("group"), "rules must stay at the root: folders override per-rule targets")
	assert.Equal(t, marker, post.Form.Get("comment"))

	got, err := p.Records(context.Background())
	require.NoError(t, err)
	type row struct{ set, typ, target string }
	var rows []row
	for _, ep := range got {
		rows = append(rows, row{ep.SetIdentifier, ep.RecordType, ep.Targets[0]})
	}
	assert.ElementsMatch(t, []row{{"p1", "A", "10.0.0.1"}, {"p1", "AAAA", "fd00::1"}, {"p2", "A", "10.0.0.1"}}, rows)
}

func TestRecordsIgnoresForeignRules(t *testing.T) {
	m := newMock(t, "p1")
	rules := m.profiles["p1"].rules
	rules["mine.example.com"] = owned("1.1.1.1", "")
	rules["hand.example.com"] = mockRule{Do: 2, Status: 1, Via: "2.2.2.2"}
	rules["other.example.com"] = mockRule{Do: 2, Status: 1, Via: "3.3.3.3", Comment: "someone else"}
	rules["blocked.example.com"] = mockRule{Do: 0, Status: 1, Comment: marker}
	p := newProvider(t, m, Config{})

	got, err := p.Records(context.Background())
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "mine.example.com", got[0].DNSName)

	require.NoError(t, p.ApplyChanges(context.Background(), &plan.Changes{Delete: got}))
	assert.NotContains(t, rules, "mine.example.com")
	assert.Contains(t, rules, "hand.example.com")
	assert.Contains(t, rules, "other.example.com")
}

func TestRefusesToOverwriteForeignRule(t *testing.T) {
	m := newMock(t, "p1")
	foreign := mockRule{Do: 2, Status: 1, Via: "2.2.2.2"}
	m.profiles["p1"].rules["hand.example.com"] = foreign
	p := newProvider(t, m, Config{})

	before := testutil.ToFloat64(collisionsSkipped.WithLabelValues("p1"))
	defer func() {
		assert.InDelta(t, 1, testutil.ToFloat64(collisionsSkipped.WithLabelValues("p1"))-before, 0, "a skipped collision must be counted")
	}()
	other := profEp("p1", "ok.example.com", "A", "8.8.8.8")
	err := p.ApplyChanges(context.Background(), create(profEp("p1", "hand.example.com", "A", "9.9.9.9"), other))
	require.NoError(t, err, "a collision must not fail the sync")
	assert.Contains(t, m.profiles["p1"].rules, "ok.example.com", "other hostnames still reconcile")
	assert.Equal(t, foreign, m.profiles["p1"].rules["hand.example.com"])
}

// Clearing a field forces delete-then-create; between the calls the hostname is
// unspoofed, so a failed create is retried once and a final failure stays visible.
func TestRecreateRetriesAFailedCreateOnce(t *testing.T) {
	clearA := func(t *testing.T, m *mockControlD, waits *[]time.Duration) error {
		m.profiles["p1"].rules["a.example.com"] = owned("1.1.1.1", "fd00::1")
		p := newProvider(t, m, Config{})
		p.sleep = func(_ context.Context, d time.Duration) error { *waits = append(*waits, d); return nil }
		return p.ApplyChanges(context.Background(), &plan.Changes{Delete: []*endpoint.Endpoint{profEp("p1", "a.example.com", "A", "1.1.1.1")}})
	}
	methods := func(m *mockControlD) []string {
		var out []string
		for _, w := range m.writes() {
			out = append(out, w.Method)
		}
		return out
	}

	t.Run("a transient create failure is retried", func(t *testing.T) {
		m := newMock(t, "p1")
		m.failWrite(http.MethodPost, http.StatusBadGateway, 1)
		var waits []time.Duration
		require.NoError(t, clearA(t, m, &waits))
		assert.Equal(t, []string{"DELETE", "POST", "POST"}, methods(m))
		assert.Equal(t, owned("", "fd00::1"), m.profiles["p1"].rules["a.example.com"])
		assert.Equal(t, []time.Duration{time.Second}, waits)
	})

	t.Run("two failures are counted and reported", func(t *testing.T) {
		m := newMock(t, "p1")
		m.failWrite(http.MethodPost, http.StatusBadGateway, 2)
		before := testutil.ToFloat64(recreateFailed.WithLabelValues("p1"))
		var waits []time.Duration
		err := clearA(t, m, &waits)
		require.Error(t, err)
		assert.NotContains(t, m.profiles["p1"].rules, "a.example.com")
		assert.InDelta(t, before+1, testutil.ToFloat64(recreateFailed.WithLabelValues("p1")), 0)
	})

	t.Run("Retry-After is honoured up to the cap", func(t *testing.T) {
		m := newMock(t, "p1")
		m.failWrite(http.MethodPost, http.StatusTooManyRequests, 1)
		m.fail.retryAfter = "300"
		var waits []time.Duration
		require.NoError(t, clearA(t, m, &waits))
		assert.Equal(t, []time.Duration{maxRetryWait}, waits)
	})

	t.Run("a rejected create is not retried", func(t *testing.T) {
		m := newMock(t, "p1")
		m.failWrite(http.MethodPost, http.StatusBadRequest, always)
		var waits []time.Duration
		require.Error(t, clearA(t, m, &waits))
		assert.Equal(t, []string{"DELETE", "POST"}, methods(m))
		assert.Empty(t, waits)
	})

	t.Run("a failed delete attempts no create", func(t *testing.T) {
		m := newMock(t, "p1")
		m.failWrite(http.MethodDelete, http.StatusBadGateway, always)
		before := testutil.ToFloat64(recreateFailed.WithLabelValues("p1"))
		var waits []time.Duration
		require.Error(t, clearA(t, m, &waits))
		assert.Equal(t, []string{"DELETE"}, methods(m))
		assert.Equal(t, owned("1.1.1.1", "fd00::1"), m.profiles["p1"].rules["a.example.com"])
		assert.InDelta(t, before, testutil.ToFloat64(recreateFailed.WithLabelValues("p1")), 0)
	})
}

// A change reconcile rejects must not leave a partial write behind.
func TestRejectedChangeWritesNothing(t *testing.T) {
	m := newMock(t, "p1")
	p := newProvider(t, m, Config{})
	err := p.ApplyChanges(context.Background(), create(profEp("p1", "a.example.com", "A", "1.1.1.1"), profEp("p1", "a.example.com", "CNAME", "x.example.net")))
	require.Error(t, err)
	assert.Empty(t, m.writes())
	assert.Empty(t, m.profiles["p1"].rules)
}

// Folder rules are invisible to the listing, so the API's refusal is the only sign.
func TestFolderRuleIsACollision(t *testing.T) {
	m := newMock(t, "p1")
	hand := mockRule{Do: 2, Status: 1, Via: "9.9.9.9", Comment: "mine", Group: 1}
	m.profiles["p1"].rules["a.example.com"] = hand
	p := newProvider(t, m, Config{})
	before := testutil.ToFloat64(collisionsSkipped.WithLabelValues("p1"))

	require.NoError(t, p.ApplyChanges(context.Background(), create(profEp("p1", "a.example.com", "A", "1.1.1.1"))))
	assert.Equal(t, hand, m.profiles["p1"].rules["a.example.com"])
	assert.InDelta(t, before+1, testutil.ToFloat64(collisionsSkipped.WithLabelValues("p1")), 0)
}

// Only the observed 400 is a collision: a throttled reply carrying the code must still stop the sync.
func TestThrottledDuplicateIsNotSwallowed(t *testing.T) {
	m := newMock(t, "p1")
	m.failWrite(http.MethodPost, http.StatusTooManyRequests, always)
	m.fail.code = 40003
	p := newProvider(t, m, Config{})

	err := p.ApplyChanges(context.Background(), create(
		profEp("p1", "a.example.com", "A", "1.1.1.1"), profEp("p1", "b.example.com", "A", "2.2.2.2"),
	))
	require.Error(t, err)
	assert.Len(t, m.writes(), 1)
}

// The same refusal after a recreate has deleted our rule is a lost record, not a collision.
func TestDuplicateAfterRecreateDeleteIsAFailure(t *testing.T) {
	m := newMock(t, "p1")
	m.profiles["p1"].rules["a.example.com"] = owned("1.1.1.1", "fd00::1")
	m.failWrite(http.MethodPost, http.StatusBadRequest, always)
	m.fail.code = 40003
	p := newProvider(t, m, Config{})
	before := testutil.ToFloat64(recreateFailed.WithLabelValues("p1"))

	err := p.ApplyChanges(context.Background(), &plan.Changes{Delete: []*endpoint.Endpoint{profEp("p1", "a.example.com", "A", "1.1.1.1")}})
	require.Error(t, err)
	assert.InDelta(t, before+1, testutil.ToFloat64(recreateFailed.WithLabelValues("p1")), 0)
}

// A 429 on the create half of a recreate must still stop the sync, or a throttled
// account would be hit with every remaining recreate.
func TestRateLimitedRecreateStopsTheSync(t *testing.T) {
	m := newMock(t, "p1")
	m.profiles["p1"].rules["a.example.com"] = owned("1.1.1.1", "fd00::1")
	m.profiles["p1"].rules["b.example.com"] = owned("2.2.2.2", "fd00::2")
	m.failWrite(http.MethodPost, http.StatusTooManyRequests, always)
	p := newProvider(t, m, Config{})
	p.sleep = func(context.Context, time.Duration) error { return nil }

	err := p.ApplyChanges(context.Background(), &plan.Changes{Delete: []*endpoint.Endpoint{
		profEp("p1", "a.example.com", "A", "1.1.1.1"), profEp("p1", "b.example.com", "A", "2.2.2.2"),
	}})
	require.Error(t, err)
	assert.Equal(t, []string{"DELETE", "POST", "POST"}, func() (out []string) {
		for _, w := range m.writes() {
			out = append(out, w.Method)
		}
		return
	}(), "the second hostname must not be touched")
	assert.Contains(t, m.profiles["p1"].rules, "b.example.com")
}

func TestTXTChangesNeverReachControlD(t *testing.T) {
	m := newMock(t, "p1")
	p := newProvider(t, m, Config{})
	txt := profEp("p1", "a.example.com", "TXT", "heritage=external-dns")
	require.NoError(t, p.ApplyChanges(context.Background(), &plan.Changes{Create: []*endpoint.Endpoint{txt}, Delete: []*endpoint.Endpoint{txt}}))
	assert.Empty(t, m.log, "no Control D request may be made for TXT-only changes")
}

// A throttled sync must stop after the first 429 instead of hammering the API
// with the remaining hostnames, and still report the failure.
func TestRateLimitStopsTheSync(t *testing.T) {
	m := newMock(t, "p1")
	p := newProvider(t, m, Config{})
	m.failWrite("", http.StatusTooManyRequests, always)

	err := p.ApplyChanges(context.Background(), create(
		profEp("p1", "a.example.com", "A", "1.1.1.1"),
		profEp("p1", "b.example.com", "A", "2.2.2.2"),
		profEp("p1", "c.example.com", "A", "3.3.3.3"),
	))
	require.Error(t, err)
	assert.Len(t, m.writes(), 1, "only the first write may reach the API")
}

// A managed rule that someone disabled or changed away from SPOOF is invisible to
// Records, so ExternalDNS plans a Create; applyOne must re-assert it rather than
// leave the hostname unmanaged.
func TestCreateReassertsDisabledOrChangedManagedRule(t *testing.T) {
	for name, edited := range map[string]mockRule{
		"disabled":    {Do: 2, Status: 0, Via: "1.1.1.1", Comment: marker},
		"not spoof":   {Do: 1, Status: 1, Via: "1.1.1.1", Comment: marker},
		"other value": {Do: 2, Status: 0, Via: "9.9.9.9", Comment: marker},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMock(t, "p1")
			m.profiles["p1"].rules["a.example.com"] = edited
			p := newProvider(t, m, Config{})

			got, err := p.Records(context.Background())
			require.NoError(t, err)
			require.Empty(t, got, "an edited managed rule must not be reported")

			require.NoError(t, p.ApplyChanges(context.Background(), create(profEp("p1", "a.example.com", "A", "1.1.1.1"))))
			assert.Equal(t, owned("1.1.1.1", ""), m.profiles["p1"].rules["a.example.com"])
		})
	}
}

// With no source declaring it, a disabled managed rule is never reported and so
// never planned for deletion: it stays behind until removed by hand.
func TestDisabledManagedRuleIsNeverDeleted(t *testing.T) {
	m := newMock(t, "p1")
	stale := mockRule{Do: 2, Status: 0, Via: "1.1.1.1", Comment: marker}
	m.profiles["p1"].rules["gone.example.com"] = stale
	p := newProvider(t, m, Config{})

	got, err := p.Records(context.Background())
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.Equal(t, stale, m.profiles["p1"].rules["gone.example.com"])
}

// A mismatch between Records and AdjustEndpoints (via vs via_v6, case, trailing
// dot, SetIdentifier) would rewrite the same rule on every sync.
func TestSyncIsIdempotent(t *testing.T) {
	m := newMock(t, "p1", "p2")
	m.profiles["p1"].rules["dual.example.com"] = owned("1.1.1.1", "fd00::1")
	m.profiles["p1"].rules["alias.example.com"] = owned("target.example.net", "")
	m.profiles["p2"].rules["v6only.example.com"] = owned("", "fd00::2")
	m.profiles["p2"].rules["*.wild.example.com"] = owned("4.4.4.4", "")
	m.profiles["p2"].rules["hand.example.com"] = mockRule{Do: 2, Status: 1, Via: "5.5.5.5"}
	p := newProvider(t, m, Config{})
	ctx := context.Background()

	current, err := p.Records(ctx)
	require.NoError(t, err)
	require.Len(t, current, 5)

	desired, err := p.AdjustEndpoints([]*endpoint.Endpoint{
		withProfiles(endpoint.NewEndpointWithTTL("Dual.Example.com.", "A", 60, "1.1.1.1"), "p1"),
		withProfiles(endpoint.NewEndpoint("dual.example.com", "AAAA", "fd00::1"), "p1"),
		withProfiles(endpoint.NewEndpoint("alias.example.com", "CNAME", "target.example.net."), "p1"),
		withProfiles(endpoint.NewEndpoint("v6only.example.com", "AAAA", "fd00::2"), "p2"),
		withProfiles(endpoint.NewEndpoint("*.wild.example.com", "A", "4.4.4.4"), "p2"),
	})
	require.NoError(t, err)

	pl := (&plan.Plan{
		Policies:       []plan.Policy{&plan.SyncPolicy{}},
		Current:        current,
		Desired:        desired,
		ManagedRecords: []string{endpoint.RecordTypeA, endpoint.RecordTypeAAAA, endpoint.RecordTypeCNAME},
	}).Calculate()
	assert.False(t, pl.Changes.HasChanges(), "unexpected changes: %+v", pl.Changes)
}

func TestMultiTargetOrderProducesSameRule(t *testing.T) {
	payload := func(targets ...string) recorded {
		m := newMock(t, "p1")
		p := newProvider(t, m, Config{})
		eps, err := p.AdjustEndpoints([]*endpoint.Endpoint{withProfiles(endpoint.NewEndpoint("a.example.com", "A", targets...), "p1")})
		require.NoError(t, err)
		require.NoError(t, p.ApplyChanges(context.Background(), create(eps...)))
		var last recorded
		for _, w := range m.writes() {
			if w.Path == "/profiles/p1/rules" {
				last = w
			}
		}
		return last
	}
	// A rule holds one target and the first wins. The dedup pass (endpoint/utils.go MergeEndpoints)
	// sorts targets, so the winner is stable; do not add a second sort here.
	assert.Equal(t, "1.1.1.1", payload("1.1.1.1", "2.2.2.2").Form.Get("via"))
	assert.Equal(t, "2.2.2.2", payload("2.2.2.2", "1.1.1.1").Form.Get("via"))
}

func TestWildcardRulesRoundTripAndDelete(t *testing.T) {
	m := newMock(t, "p1")
	m.profiles["p1"].rules["*.example.com"] = owned("1.1.1.1", "")
	m.profiles["p1"].rules["server-*.example.com"] = owned("2.2.2.2", "")
	p := newProvider(t, m, Config{})

	got, err := p.Records(context.Background())
	require.NoError(t, err)
	require.Len(t, got, 2)

	var wild []*endpoint.Endpoint
	for _, ep := range got {
		if ep.DNSName == "*.example.com" {
			wild = append(wild, ep)
		}
	}
	require.NoError(t, p.ApplyChanges(context.Background(), &plan.Changes{Delete: wild}))
	assert.NotContains(t, m.profiles["p1"].rules, "*.example.com")
	assert.Contains(t, m.profiles["p1"].rules, "server-*.example.com")
}

func TestBadTokenFails(t *testing.T) {
	m := newMock(t, "p1")
	p, err := New(newBadTokenClient(m), Config{OwnerComment: marker})
	require.NoError(t, err)
	_, err = p.Records(context.Background())
	require.Error(t, err)
}

func TestDomainFilterExposed(t *testing.T) {
	p := newProvider(t, newMock(t), Config{DomainFilter: []string{"example.com"}})
	f := p.GetDomainFilter()
	assert.True(t, f.Match("a.example.com"))
	assert.False(t, f.Match("a.other.org"))
}
