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
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/external-dns/endpoint"

	"github.com/j0sh3rs/external-dns-controld-webhook/internal/controld"
)

func TestReadyFollowsTheToken(t *testing.T) {
	m := newMock(t, "p1")
	p := newProvider(t, m, Config{})
	require.NoError(t, p.Ready(context.Background()))

	bad, err := New(newBadTokenClient(m), Config{OwnerComment: marker})
	require.NoError(t, err)
	assert.Error(t, bad.Ready(context.Background()))
	_, err = bad.Records(context.Background())
	assert.Error(t, err, "profile discovery failure must not read as no records")
}

func TestRecordsFailsWhenAProfileCannotBeListed(t *testing.T) {
	p := newProvider(t, newMock(t, "p1"), Config{Profiles: []string{"p1", "gone"}})
	_, err := p.Records(context.Background())
	assert.Error(t, err)
}

func TestAdjustEndpointsDropsTargetless(t *testing.T) {
	p := newProvider(t, newMock(t), Config{DefaultProfiles: []string{"p1"}})
	out, err := p.AdjustEndpoints([]*endpoint.Endpoint{endpoint.NewEndpoint("a.example.com", "A")})
	require.NoError(t, err)
	assert.Empty(t, out)
}

func TestApplyChangesContinuesPastAFailedProfile(t *testing.T) {
	m := newMock(t, "p2")
	p := newProvider(t, m, Config{})
	err := p.ApplyChanges(context.Background(), create(
		profEp("gone", "a.example.com", "A", "192.0.2.1"),
		profEp("gone", "b.example.com", "A", "192.0.2.1"),
		profEp("p2", "a.example.com", "A", "192.0.2.1"),
	))
	require.Error(t, err)
	assert.Len(t, m.writes(), 1, "the healthy profile is still written")
}

func TestApplyChangesRejectsMissingProfile(t *testing.T) {
	m := newMock(t, "p1")
	p := newProvider(t, m, Config{})
	err := p.ApplyChanges(context.Background(), create(endpoint.NewEndpoint("a.example.com", "A", "192.0.2.1")))
	require.ErrorContains(t, err, "SetIdentifier")
	assert.Empty(t, m.writes())
}

func TestApplyChangesStopsWhenListingIsThrottled(t *testing.T) {
	calls := 0
	hc := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	p, err := New(controld.NewClient("http://127.0.0.1", "token", hc), Config{OwnerComment: marker})
	require.NoError(t, err)
	err = p.ApplyChanges(context.Background(), create(
		profEp("p1", "a.example.com", "A", "192.0.2.1"),
		profEp("p2", "a.example.com", "A", "192.0.2.1"),
	))
	require.Error(t, err)
	assert.Equal(t, 1, calls)
}

func TestSleepReturnsOnExpiryOrCancel(t *testing.T) {
	assert.NoError(t, sleep(context.Background(), time.Millisecond))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	assert.ErrorIs(t, sleep(ctx, time.Hour), context.Canceled)
}
