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
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func FuzzClientResponse(f *testing.F) {
	f.Add(200, `{"success":true,"body":{"rules":[{"PK":"h.example.com","action":{"do":2,"via":"192.0.2.1","status":1}}]}}`)
	f.Add(200, `{"success":false,"error":{"message":"nope","code":1}}`)
	f.Add(429, `<html>slow down</html>`)
	f.Add(200, ``)
	f.Fuzz(func(t *testing.T, status int, body string) {
		if status < 200 || status > 599 {
			return
		}
		hc := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}
		_, err := NewClient("http://127.0.0.1", "token", hc).ListRules(context.Background(), "abc1234x", 0)
		var env struct {
			Success bool `json:"success"`
		}
		// A failed reply must never read as an empty rule list.
		if parsed := json.Unmarshal([]byte(body), &env) == nil; status > 299 || !parsed || !env.Success {
			assert.Error(t, err)
		}
	})
}

func FuzzValidateBaseURL(f *testing.F) {
	for _, s := range []string{"https://api.controld.com", "http://127.0.0.1:8080", "http://[::1]", "http://localhost.evil.com", "HTTP://LOCALHOST"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		if ValidateBaseURL(raw) != nil {
			return
		}
		u, err := url.Parse(raw)
		assert.NoError(t, err)
		if u.Scheme != "https" {
			h := u.Hostname()
			assert.Equal(t, "http", u.Scheme)
			assert.True(t, h == "localhost" || net.ParseIP(h).IsLoopback(), "cleartext to %q", h)
		}
	})
}
