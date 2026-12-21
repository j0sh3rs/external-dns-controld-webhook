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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"testing"

	"github.com/j0sh3rs/external-dns-controld-webhook/internal/controld"
)

const testToken = "test-token"

type recorded struct {
	Method string
	Path   string
	Form   url.Values
}

type mockRule struct {
	Do, Status, Group int
	Via, ViaV6        string
	Comment           string
}

type mockProfile struct {
	folders map[int]string
	rules   map[string]mockRule
}

// mockControlD is an in-memory stand-in for the Control D API that follows the
// documented request/response shapes (form-encoded writes, {success, body} envelopes).
type mockControlD struct {
	t        *testing.T
	srv      *httptest.Server
	mu       sync.Mutex
	profiles map[string]*mockProfile
	nextID   int
	log      []recorded
	fail     *writeFailure
}

// always makes a writeFailure apply to every matching write.
const always = -1

type writeFailure struct {
	method     string // empty matches any write
	status     int
	left       int
	retryAfter string
	code       int
}

// failWrite makes the next times matching writes fail with status, replacing any earlier setting.
func (m *mockControlD) failWrite(method string, status, times int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fail = &writeFailure{method: method, status: status, left: times}
}

// failing answers the write with the configured failure and consumes one use. Callers hold m.mu.
func (m *mockControlD) failing(w http.ResponseWriter, method string) bool {
	f := m.fail
	if f == nil || f.left == 0 || (f.method != "" && f.method != method) {
		return false
	}
	if f.left > 0 {
		f.left--
	}
	if f.retryAfter != "" {
		w.Header().Set("Retry-After", f.retryAfter)
	}
	if f.code == 40003 {
		replyExists(w, f.status)
		return true
	}
	reply(w, f.status, nil)
	return true
}

func newMock(t *testing.T, profileIDs ...string) *mockControlD {
	m := &mockControlD{t: t, profiles: map[string]*mockProfile{}, nextID: 100}
	for _, id := range profileIDs {
		m.profiles[id] = &mockProfile{folders: map[int]string{}, rules: map[string]mockRule{}}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /profiles", m.listProfiles)
	mux.HandleFunc("GET /profiles/{p}/groups", m.listGroups)
	mux.HandleFunc("POST /profiles/{p}/groups", m.createGroup)
	mux.HandleFunc("GET /profiles/{p}/rules/{f}", m.listRules)
	mux.HandleFunc("POST /profiles/{p}/rules", m.writeRule)
	mux.HandleFunc("PUT /profiles/{p}/rules", m.writeRule)
	mux.HandleFunc("DELETE /profiles/{p}/rules/{h}", m.deleteRule)
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			reply(w, http.StatusUnauthorized, nil)
			return
		}
		_ = r.ParseForm()
		m.mu.Lock()
		m.log = append(m.log, recorded{r.Method, r.URL.Path, r.PostForm})
		m.mu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mockControlD) client() *controld.Client {
	return controld.NewClient(m.srv.URL, testToken, m.srv.Client())
}

func newBadTokenClient(m *mockControlD) *controld.Client {
	return controld.NewClient(m.srv.URL, "wrong", m.srv.Client())
}

func (m *mockControlD) writes() []recorded {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []recorded
	for _, r := range m.log {
		if r.Method != http.MethodGet {
			out = append(out, r)
		}
	}
	return out
}

func replyExists(w http.ResponseWriter, status int) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": map[string]any{"message": "Custom Rule already exists", "code": 40003}})
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"success": status < 300, "body": body})
}

func (m *mockControlD) profile(w http.ResponseWriter, r *http.Request) *mockProfile {
	p := m.profiles[r.PathValue("p")]
	if p == nil {
		reply(w, http.StatusNotFound, nil)
	}
	return p
}

func (m *mockControlD) listProfiles(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ps []map[string]string
	for id := range m.profiles {
		ps = append(ps, map[string]string{"PK": id, "name": id})
	}
	reply(w, 200, map[string]any{"profiles": ps})
}

func (m *mockControlD) listGroups(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.profile(w, r)
	if p == nil {
		return
	}
	gs := []map[string]any{}
	for id, name := range p.folders {
		gs = append(gs, map[string]any{"PK": id, "group": name})
	}
	reply(w, 200, map[string]any{"groups": gs})
}

func (m *mockControlD) createGroup(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.profile(w, r)
	if p == nil {
		return
	}
	m.nextID++
	p.folders[m.nextID] = r.PostForm.Get("name")
	reply(w, 200, map[string]any{"groups": []map[string]any{{"PK": m.nextID, "group": r.PostForm.Get("name")}}})
}

func (m *mockControlD) listRules(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.profile(w, r)
	if p == nil {
		return
	}
	folder, _ := strconv.Atoi(r.PathValue("f"))
	rules := []map[string]any{}
	for host, mr := range p.rules {
		if mr.Group != folder {
			continue
		}
		action := map[string]any{"do": mr.Do, "status": mr.Status}
		if mr.Via != "" {
			action["via"] = mr.Via
		}
		if mr.ViaV6 != "" {
			action["via_v6"] = mr.ViaV6
		}
		entry := map[string]any{"PK": host, "group": mr.Group, "order": 1, "action": action}
		if mr.Comment != "" {
			entry["comment"] = mr.Comment
		}
		rules = append(rules, entry)
	}
	reply(w, 200, map[string]any{"rules": rules})
}

func (m *mockControlD) writeRule(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failing(w, r.Method) {
		return
	}
	p := m.profile(w, r)
	if p == nil {
		return
	}
	f := r.PostForm
	// Mirrors the live API: an empty via is a 400.
	if _, ok := f["via"]; ok && f.Get("via") == "" {
		reply(w, http.StatusBadRequest, nil)
		return
	}
	do, _ := strconv.Atoi(f.Get("do"))
	status, _ := strconv.Atoi(f.Get("status"))
	group, _ := strconv.Atoi(f.Get("group"))
	for _, h := range f["hostnames[]"] {
		// The live API refuses to create a hostname that has a rule anywhere, folders included.
		if _, ok := p.rules[h]; ok && r.Method == http.MethodPost {
			replyExists(w, http.StatusBadRequest)
			return
		}
		// A PUT without via/via_v6 leaves the stored field untouched, as the live API does.
		prev := p.rules[h]
		nr := mockRule{Do: do, Status: status, Group: group, Via: f.Get("via"), ViaV6: f.Get("via_v6"), Comment: f.Get("comment")}
		if r.Method == http.MethodPut {
			if nr.Via == "" {
				nr.Via = prev.Via
			}
			if nr.ViaV6 == "" {
				nr.ViaV6 = prev.ViaV6
			}
		}
		p.rules[h] = nr
	}
	reply(w, 200, map[string]any{})
}

func (m *mockControlD) deleteRule(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failing(w, r.Method) {
		return
	}
	p := m.profile(w, r)
	if p == nil {
		return
	}
	delete(p.rules, r.PathValue("h"))
	reply(w, 200, map[string]any{})
}
