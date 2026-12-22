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
	"errors"
	"fmt"
	"net"
	"strings"

	"sigs.k8s.io/external-dns/endpoint"

	"github.com/j0sh3rs/external-dns-controld-webhook/internal/controld"
)

// This file decides, without I/O, what a hostname's rule should become. The
// record-type to rule-field mapping is ruleTargets (read) and ruleVia (write);
// adding a record type also means supportedType, the CNAME exclusion in
// reconcile, and AdjustEndpoints.

// supportedType also guards ApplyChanges: the TXT registry injects owner-marker
// TXT endpoints there, and Control D has no TXT rules. Run with --registry=noop.
func supportedType(t string) bool {
	return t == endpoint.RecordTypeA || t == endpoint.RecordTypeAAAA || t == endpoint.RecordTypeCNAME
}

// edit accumulates the record-type level changes for one rule.
type edit struct {
	set map[string]string
	del map[string]bool
}

type actionKind int

const (
	actNone     actionKind = iota // no rule wanted and none exists
	actLeave                      // a collision: the rule is not owned
	actCreate                     // no rule exists
	actModify                     // PUT the new rule over the owned one
	actRecreate                   // a field must be cleared, which a PUT cannot do
	actDelete                     // no record type is left
)

type action struct {
	kind actionKind
	rule controld.Rule // the desired rule for create, modify and recreate
}

type target struct{ typ, value string }

// ruleTargets lists the record types an owned rule currently answers. A rule that
// is disabled or not a spoof answers nothing, so Records hides it and ExternalDNS
// plans a Create, which reconcile then turns into a modify that re-asserts it.
func ruleTargets(r controld.Rule) []target {
	if r.Do != controld.DoSpoof || r.Status != 1 {
		return nil
	}
	var out []target
	// via carries an IPv4 address or a hostname; tolerate an IPv6 address there too.
	if r.Via != "" {
		switch ip := net.ParseIP(r.Via); {
		case ip == nil:
			out = append(out, target{endpoint.RecordTypeCNAME, r.Via})
		case ip.To4() != nil:
			out = append(out, target{endpoint.RecordTypeA, r.Via})
		default:
			out = append(out, target{endpoint.RecordTypeAAAA, r.Via})
		}
	}
	if r.ViaV6 != "" {
		out = append(out, target{endpoint.RecordTypeAAAA, r.ViaV6})
	}
	return out
}

// ruleVia returns the via and via_v6 fields that encode the per-type targets in state.
func ruleVia(state map[string]string) (via, viaV6 string) {
	via, viaV6 = state[endpoint.RecordTypeA], state[endpoint.RecordTypeAAAA]
	if c := state[endpoint.RecordTypeCNAME]; c != "" {
		via = strings.TrimSuffix(c, ".")
	}
	return via, viaV6
}

// reconcile applies e to the rule currently stored for host (nil if none) and
// returns the one write that gets there. Only a rule carrying owner is touched.
func reconcile(owner, host string, cur *controld.Rule, e *edit) (action, error) {
	if cur != nil && cur.Comment != owner {
		return action{kind: actLeave}, nil
	}
	state := map[string]string{}
	if cur != nil {
		for _, t := range ruleTargets(*cur) {
			state[t.typ] = t.value
		}
	}
	for typ := range e.del {
		delete(state, typ)
	}
	for typ, v := range e.set {
		state[typ] = v
	}
	// An empty or root-only target would be written as an empty via, which the API rejects.
	for typ, v := range state {
		if strings.TrimSuffix(v, ".") == "" {
			return action{}, fmt.Errorf("empty %s target", typ)
		}
	}
	if state[endpoint.RecordTypeCNAME] != "" && (state[endpoint.RecordTypeA] != "" || state[endpoint.RecordTypeAAAA] != "") {
		return action{}, errors.New("CNAME cannot coexist with A/AAAA on the same hostname")
	}
	if len(state) == 0 {
		if cur == nil {
			return action{kind: actNone}, nil
		}
		return action{kind: actDelete}, nil
	}
	rule := controld.Rule{Hostname: host, Do: controld.DoSpoof, Status: 1, Group: rootFolder, Comment: owner}
	rule.Via, rule.ViaV6 = ruleVia(state)
	if cur == nil {
		return action{kind: actCreate, rule: rule}, nil
	}
	// The API rejects an empty via and ignores an omitted one on PUT, so a
	// field can only be cleared by recreating the rule (verified live).
	if (cur.Via != "" && rule.Via == "") || (cur.ViaV6 != "" && rule.ViaV6 == "") {
		return action{kind: actRecreate, rule: rule}, nil
	}
	return action{kind: actModify, rule: rule}, nil
}
