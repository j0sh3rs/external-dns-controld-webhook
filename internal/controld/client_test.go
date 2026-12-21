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

package controld

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func serve(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return NewClient(srv.URL, "t", srv.Client())
}

func TestSuccessFalseEnvelopeIsAnErrorEvenOn200(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"success":false,"error":{"message":"nope"}}`))
	})
	_, err := c.ListProfiles(context.Background())
	var ae *APIError
	require.True(t, errors.As(err, &ae))
	assert.Equal(t, "nope", ae.Message)
	assert.False(t, ae.Temporary())
}

func TestNonJSONErrorBodyIsTruncated(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(strings.Repeat("x", 1000)))
	})
	err := c.DeleteRule(context.Background(), "p", "a.example.com")
	var ae *APIError
	require.True(t, errors.As(err, &ae))
	assert.Len(t, ae.Message, 256)
	assert.True(t, ae.Temporary())
}

// A 200 that is not JSON must not read as "no rules": the planner would treat every rule as missing.
func TestUnparseableListResponseIsAnError(t *testing.T) {
	for name, body := range map[string]string{
		"html":      "<html>maintenance</html>",
		"empty":     "",
		"truncated": `{"success":true,"body":{"rules":[{"PK":"a.example.com"`,
	} {
		t.Run(name, func(t *testing.T) {
			c := serve(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) })
			_, err := c.ListRules(context.Background(), "p", 0)
			require.Error(t, err)
		})
	}
}

func TestWriteTolerantOfEmptyBody(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	require.NoError(t, c.CreateRule(context.Background(), "p", Rule{Hostname: "a.example.com", Do: DoSpoof, Status: 1, Via: "1.1.1.1"}))
}

func TestRuleFormOmitsEmptyVia(t *testing.T) {
	form := ruleForm(Rule{Hostname: "a.example.com", Do: DoSpoof, Status: 1, Group: 0, Comment: "c", ViaV6: "fd00::1"})
	assert.Equal(t, "a.example.com", form.Get("hostnames[]"))
	assert.Equal(t, "2", form.Get("do"))
	assert.Equal(t, "fd00::1", form.Get("via_v6"))
	_, hasVia := form["via"]
	assert.False(t, hasVia, "the live API rejects an empty via")
}

func TestDeleteWildcardUsesEscapedPathSegment(t *testing.T) {
	var got string
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Method + " " + r.URL.EscapedPath()
		w.WriteHeader(http.StatusOK)
	})
	require.NoError(t, c.DeleteRule(context.Background(), "abc1234x", "*.example.com"))
	// Wildcard delete with this encoding passed against the live API.
	assert.Equal(t, "DELETE /profiles/abc1234x/rules/%2A.example.com", got)
}

func TestRequestsAreCountedByStatus(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) })
	before := testutil.ToFloat64(apiRequests.WithLabelValues("GET", "429"))
	_, _ = c.ListProfiles(context.Background())
	assert.InDelta(t, 1, testutil.ToFloat64(apiRequests.WithLabelValues("GET", "429"))-before, 0)
}

func TestAuthorizationHeaderIsSent(t *testing.T) {
	var auth string
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"success":true,"body":{"profiles":[]}}`))
	})
	_, err := c.ListProfiles(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "Bearer t", auth)
}

func TestThrottledResponseCarriesRetryAfter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(srv.Close)

	_, err := NewClient(srv.URL, "t", srv.Client()).ListProfiles(context.Background())
	var ae *APIError
	require.True(t, errors.As(err, &ae))
	assert.True(t, ae.RateLimited())
	assert.True(t, ae.Temporary())
	assert.Equal(t, "30", ae.RetryAfter)
	assert.Contains(t, err.Error(), "retry after 30")
}
