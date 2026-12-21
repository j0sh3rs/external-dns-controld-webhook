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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/j0sh3rs/external-dns-controld-webhook/internal/controld"
)

func TestReconcile(t *testing.T) {
	rule := func(via, viaV6 string) *controld.Rule {
		return &controld.Rule{Hostname: "a.example.com", Do: controld.DoSpoof, Status: 1, Via: via, ViaV6: viaV6, Comment: marker}
	}
	want := func(via, viaV6 string) controld.Rule { return *rule(via, viaV6) }
	set := func(kv ...string) map[string]string {
		m := map[string]string{}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	del := func(types ...string) map[string]bool {
		m := map[string]bool{}
		for _, typ := range types {
			m[typ] = true
		}
		return m
	}
	disabled := rule("1.1.1.1", "")
	disabled.Status = 0
	notSpoof := rule("1.1.1.1", "")
	notSpoof.Do = 1
	foreign := rule("1.1.1.1", "")
	foreign.Comment = "hand made"

	for name, c := range map[string]struct {
		cur  *controld.Rule
		e    edit
		kind actionKind
		rule controld.Rule
	}{
		"foreign rule is left alone":         {foreign, edit{set: set("A", "9.9.9.9")}, actLeave, controld.Rule{}},
		"nothing wanted and nothing stored":  {nil, edit{del: del("A")}, actNone, controld.Rule{}},
		"new rule":                           {nil, edit{set: set("A", "1.1.1.1")}, actCreate, want("1.1.1.1", "")},
		"last record type deleted":           {rule("1.1.1.1", ""), edit{del: del("A")}, actDelete, controld.Rule{}},
		"update keeps the sibling type":      {rule("1.1.1.1", "fd00::1"), edit{del: del("A"), set: set("A", "9.9.9.9")}, actModify, want("9.9.9.9", "fd00::1")},
		"deleting one type clears a field":   {rule("1.1.1.1", "fd00::1"), edit{del: del("A")}, actRecreate, want("", "fd00::1")},
		"A to CNAME swaps via in place":      {rule("1.1.1.1", ""), edit{del: del("A"), set: set("CNAME", "t.example.net.")}, actModify, want("t.example.net", "")},
		"disabled owned rule is re-asserted": {disabled, edit{set: set("A", "1.1.1.1")}, actModify, want("1.1.1.1", "")},
		"non-spoof owned rule is rewritten":  {notSpoof, edit{set: set("A", "1.1.1.1")}, actModify, want("1.1.1.1", "")},
	} {
		t.Run(name, func(t *testing.T) {
			if c.e.set == nil {
				c.e.set = map[string]string{}
			}
			if c.e.del == nil {
				c.e.del = map[string]bool{}
			}
			got, err := reconcile(marker, "a.example.com", c.cur, &c.e)
			require.NoError(t, err)
			assert.Equal(t, c.kind, got.kind)
			assert.Equal(t, c.rule, got.rule)
		})
	}

	t.Run("ruleTargets reads each field", func(t *testing.T) {
		assert.Equal(t, []target{{"A", "1.1.1.1"}}, ruleTargets(*rule("1.1.1.1", "")))
		assert.Equal(t, []target{{"CNAME", "t.example.net"}}, ruleTargets(*rule("t.example.net", "")))
		assert.Equal(t, []target{{"AAAA", "fd00::1"}}, ruleTargets(*rule("fd00::1", "")), "an IPv6 address in via is tolerated")
		assert.Equal(t, []target{{"A", "1.1.1.1"}, {"AAAA", "fd00::1"}}, ruleTargets(*rule("1.1.1.1", "fd00::1")))
		assert.Empty(t, ruleTargets(*disabled))
		assert.Empty(t, ruleTargets(*notSpoof))
	})

	t.Run("CNAME cannot coexist with an address", func(t *testing.T) {
		_, err := reconcile(marker, "a.example.com", nil, &edit{set: set("A", "1.1.1.1", "CNAME", "x.example.net"), del: map[string]bool{}})
		require.Error(t, err)
	})
}
