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
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/external-dns/endpoint"
	"sigs.k8s.io/external-dns/plan"

	"github.com/j0sh3rs/external-dns-controld-webhook/internal/controld"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func FuzzReconcile(f *testing.F) {
	f.Add(true, "ours", "192.0.2.1", "", "A", "192.0.2.2", false)
	f.Add(true, "theirs", "192.0.2.1", "", "A", "192.0.2.2", false)
	f.Add(true, "ours", "192.0.2.1", "2001:db8::1", "AAAA", "", true)
	f.Add(false, "", "", "", "CNAME", ".", false)
	f.Fuzz(func(t *testing.T, exists bool, comment, via, viaV6, typ, value string, del bool) {
		if !supportedType(typ) {
			return
		}
		var cur *controld.Rule
		if exists {
			cur = &controld.Rule{Hostname: "h.example.com", Do: controld.DoSpoof, Status: 1, Comment: comment, Via: via, ViaV6: viaV6}
		}
		e := &edit{set: map[string]string{}, del: map[string]bool{}}
		if del {
			e.del[typ] = true
		} else {
			e.set[typ] = value
		}
		act, err := reconcile("ours", "h.example.com", cur, e)
		if err != nil {
			return
		}
		if exists && comment != "ours" {
			assert.Equal(t, actLeave, act.kind, "foreign rule must be left alone")
			return
		}
		switch act.kind {
		case actCreate, actModify, actRecreate:
			assert.True(t, act.rule.Via != "" || act.rule.ViaV6 != "", "a written rule needs a target")
			assert.Equal(t, "ours", act.rule.Comment)
		}
	})
}

func FuzzAdjustEndpoints(f *testing.F) {
	f.Add([]byte(`[{"dnsName":"h.example.com","recordType":"A","targets":["192.0.2.1"]}]`))
	f.Add([]byte(`[null]`))
	f.Fuzz(func(t *testing.T, data []byte) {
		var eps []*endpoint.Endpoint
		if json.Unmarshal(data, &eps) != nil {
			return
		}
		p, err := New(nil, Config{OwnerComment: "ours", DefaultProfiles: []string{"abc1234x"}})
		require.NoError(t, err)
		out, err := p.AdjustEndpoints(eps)
		if err != nil {
			return
		}
		for _, ep := range out {
			assert.Len(t, ep.Targets, 1)
			assert.True(t, supportedType(ep.RecordType))
		}
	})
}

func FuzzApplyChanges(f *testing.F) {
	f.Add([]byte(`{"create":[{"dnsName":"h.example.com","recordType":"A","targets":["192.0.2.1"],"setIdentifier":"abc1234x"}]}`))
	f.Add([]byte(`{"create":[null],"updateOld":[null],"updateNew":[null],"delete":[null]}`))
	f.Add([]byte(`{"create":[{"dnsName":"h.example.com","recordType":"CNAME","targets":["."],"setIdentifier":"abc1234x"}]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		var changes plan.Changes
		if json.Unmarshal(data, &changes) != nil {
			return
		}
		api := roundTrip(func(r *http.Request) (*http.Response, error) {
			if r.Method == http.MethodPost || r.Method == http.MethodPut {
				require.NoError(t, r.ParseForm())
				assert.True(t, r.PostForm.Get("via") != "" || r.PostForm.Get("via_v6") != "", "a written rule needs a target")
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"success":true,"body":{"rules":[]}}`))}, nil
		})
		p, err := New(controld.NewClient("http://127.0.0.1", "token", &http.Client{Transport: api}), Config{OwnerComment: "ours"})
		require.NoError(t, err)
		p.sleep = func(context.Context, time.Duration) error { return nil }
		_ = p.ApplyChanges(context.Background(), &changes)
	})
}
