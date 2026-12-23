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

package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/external-dns/endpoint"
	"sigs.k8s.io/external-dns/plan"
	extprovider "sigs.k8s.io/external-dns/provider"
	"sigs.k8s.io/external-dns/provider/webhook/api"
)

type fakeProvider struct {
	extprovider.BaseProvider
	applied *plan.Changes
}

func (f *fakeProvider) Records(context.Context) ([]*endpoint.Endpoint, error) {
	ep := endpoint.NewEndpoint("a.example.com", "A", "1.2.3.4")
	ep.SetIdentifier = "p1"
	return []*endpoint.Endpoint{ep}, nil
}

func (f *fakeProvider) ApplyChanges(_ context.Context, c *plan.Changes) error {
	f.applied = c
	return nil
}

func (f *fakeProvider) AdjustEndpoints(eps []*endpoint.Endpoint) ([]*endpoint.Endpoint, error) {
	for _, ep := range eps {
		ep.SetIdentifier = "p1"
	}
	return eps, nil
}

func (f *fakeProvider) GetDomainFilter() endpoint.DomainFilterInterface {
	return endpoint.NewDomainFilter([]string{"example.com"})
}

func TestWebhookContract(t *testing.T) {
	fp := &fakeProvider{}
	srv := httptest.NewServer(WebhookHandler(fp))
	t.Cleanup(srv.Close)

	resp, err := http.Get(srv.URL + "/")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, api.MediaTypeFormatAndVersion, resp.Header.Get("Content-Type"))
	var filter struct{ Include []string }
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&filter))
	assert.Equal(t, []string{"example.com"}, filter.Include)

	resp, err = http.Get(srv.URL + "/records")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, api.MediaTypeFormatAndVersion, resp.Header.Get("Content-Type"))
	var recs []*endpoint.Endpoint
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&recs))
	require.Len(t, recs, 1)
	assert.Equal(t, "p1", recs[0].SetIdentifier)

	post := func(path, body string) *http.Response {
		req, err := http.NewRequest(http.MethodPost, srv.URL+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", api.MediaTypeFormatAndVersion)
		r, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		t.Cleanup(func() { _ = r.Body.Close() })
		return r
	}

	r := post("/adjustendpoints", `[{"dnsName":"b.example.com","recordType":"A","targets":["5.6.7.8"]}]`)
	defer func() { _ = r.Body.Close() }()
	assert.Equal(t, http.StatusOK, r.StatusCode)
	var adjusted []*endpoint.Endpoint
	require.NoError(t, json.NewDecoder(r.Body).Decode(&adjusted))
	require.Len(t, adjusted, 1)
	assert.Equal(t, "p1", adjusted[0].SetIdentifier)

	r = post("/records", `{"Create":[{"dnsName":"b.example.com","recordType":"A","targets":["5.6.7.8"],"setIdentifier":"p1"}]}`)
	defer func() { _ = r.Body.Close() }()
	assert.Equal(t, http.StatusNoContent, r.StatusCode)
	require.NotNil(t, fp.applied)
	assert.Equal(t, "b.example.com", fp.applied.Create[0].DNSName)
}

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestHealthzIgnoresReadiness(t *testing.T) {
	h := HealthHandler(func(context.Context) error { return errors.New("down") })
	assert.Equal(t, http.StatusOK, get(h, "/healthz").Code)
}

func TestReadyzReflectsAPIAndIsCached(t *testing.T) {
	calls := 0
	var failure error
	h := HealthHandler(func(context.Context) error { calls++; return failure })

	assert.Equal(t, http.StatusOK, get(h, "/readyz").Code)
	failure = errors.New("revoked token")
	assert.Equal(t, http.StatusOK, get(h, "/readyz").Code, "answer is cached, so the API is not called per probe")
	assert.Equal(t, 1, calls)

	failing := HealthHandler(func(context.Context) error { return errors.New("revoked token") })
	rec := get(failing, "/readyz")
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.NotContains(t, rec.Body.String(), "revoked", "the cause belongs in the log, not the response")
}

func TestMetricsEndpoint(t *testing.T) {
	rec := get(HealthHandler(func(context.Context) error { return nil }), "/metrics")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "go_goroutines")
}
