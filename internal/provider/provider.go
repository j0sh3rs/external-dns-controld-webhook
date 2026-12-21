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

// Package provider maps ExternalDNS endpoints onto Control D custom rules.
//
// Each Control D profile is modelled as a distinct SetIdentifier, so the same
// hostname can carry a different target per profile. Rules this webhook writes
// are root rules carrying an owner comment; any other rule is foreign and is
// never read, modified or deleted. A folder cannot be the boundary: rules
// inside a folder take the folder's action, so per-host targets are lost.
package provider

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	log "github.com/sirupsen/logrus"
	"sigs.k8s.io/external-dns/endpoint"
	"sigs.k8s.io/external-dns/plan"
	extprovider "sigs.k8s.io/external-dns/provider"

	"github.com/j0sh3rs/external-dns-controld-webhook/internal/controld"
)

// ProfilesProperty is the per-endpoint designator listing target profile IDs
// (comma separated). Set it with the annotation
// external-dns.kubernetes.io/webhook-controld-profiles.
const ProfilesProperty = "webhook/controld-profiles"

// collisionsSkipped counts hostnames left alone because a rule without our owner
// comment already exists: the condition operators must not miss.
var collisionsSkipped = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "controld_collisions_skipped_total",
	Help: "Hostnames skipped because a rule with a different owner comment already exists.",
}, []string{"profile"})

// recreateFailed counts rules deleted but not recreated: until the next sync the
// hostname is unspoofed and resolves upstream.
var recreateFailed = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "controld_recreate_failed_total",
	Help: "Rules deleted to clear a field whose recreation failed, leaving the hostname without a rule until the next sync.",
}, []string{"profile"})

// maxRetryWait caps how long a recreate waits on Retry-After; a sync must not stall on it.
const maxRetryWait = 5 * time.Second

// Ready reports whether the Control D API accepts the token.
func (p *Provider) Ready(ctx context.Context) error {
	_, err := p.api.ListProfiles(ctx)
	return err
}

type Config struct {
	// Profiles restricts the managed profile IDs; empty means every profile on the account.
	Profiles []string
	// DefaultProfiles apply to endpoints without a ProfilesProperty designator.
	DefaultProfiles []string
	// OwnerComment is written to every managed rule's comment (max 64 chars) and is
	// the ownership boundary: only root rules with exactly this comment are managed.
	OwnerComment string
	DomainFilter []string
}

// rootFolder is where managed rules live, so they keep their own action.
const rootFolder = 0

type Provider struct {
	extprovider.BaseProvider
	api *controld.Client
	cfg Config
	// sleep is replaced in tests so the recreate retry does not wait.
	sleep func(context.Context, time.Duration) error
}

func New(api *controld.Client, cfg Config) (*Provider, error) {
	if cfg.OwnerComment == "" || len(cfg.OwnerComment) > 64 {
		return nil, errors.New("owner comment must be 1-64 characters: it is the ownership boundary for managed rules")
	}
	return &Provider{api: api, cfg: cfg, sleep: sleep}, nil
}

func (p *Provider) GetDomainFilter() endpoint.DomainFilterInterface {
	return endpoint.NewDomainFilter(p.cfg.DomainFilter)
}

func (p *Provider) managedProfiles(ctx context.Context) ([]string, error) {
	if len(p.cfg.Profiles) > 0 {
		return p.cfg.Profiles, nil
	}
	profiles, err := p.api.ListProfiles(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(profiles))
	for _, pr := range profiles {
		ids = append(ids, pr.PK)
	}
	return ids, nil
}

func (p *Provider) Records(ctx context.Context) ([]*endpoint.Endpoint, error) {
	profiles, err := p.managedProfiles(ctx)
	if err != nil {
		return nil, softIfTemporary(err)
	}
	var out []*endpoint.Endpoint
	for _, profile := range profiles {
		rules, err := p.api.ListRules(ctx, profile, rootFolder)
		if err != nil {
			return nil, softIfTemporary(err)
		}
		for _, r := range rules {
			if r.Comment == p.cfg.OwnerComment {
				out = append(out, ruleEndpoints(profile, r)...)
			}
		}
	}
	return out, nil
}

// ruleEndpoints and ruleVia are the two halves of the record-type to rule-field
// mapping (A/CNAME in via, AAAA in via_v6). A new record type must also be added
// to supportedType and to the CNAME-exclusion check in applyOne.
func ruleEndpoints(profile string, r controld.Rule) []*endpoint.Endpoint {
	if r.Do != controld.DoSpoof || r.Status != 1 {
		return nil
	}
	var out []*endpoint.Endpoint
	add := func(typ, target string) {
		ep := endpoint.NewEndpoint(r.Hostname, typ, target)
		ep.SetIdentifier = profile
		out = append(out, ep)
	}
	// via carries an IPv4 address or a hostname; tolerate an IPv6 address there too.
	if r.Via != "" {
		switch ip := net.ParseIP(r.Via); {
		case ip == nil:
			add(endpoint.RecordTypeCNAME, r.Via)
		case ip.To4() != nil:
			add(endpoint.RecordTypeA, r.Via)
		default:
			add(endpoint.RecordTypeAAAA, r.Via)
		}
	}
	if r.ViaV6 != "" {
		add(endpoint.RecordTypeAAAA, r.ViaV6)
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

// AdjustEndpoints expands every candidate into one endpoint per target profile
// and strips what Control D cannot represent (TTLs, extra targets, other types).
func (p *Provider) AdjustEndpoints(eps []*endpoint.Endpoint) ([]*endpoint.Endpoint, error) {
	var out []*endpoint.Endpoint
	for _, ep := range eps {
		if !supportedType(ep.RecordType) {
			log.Warnf("controld: skipping %s %s: unsupported record type", ep.RecordType, ep.DNSName)
			continue
		}
		if len(ep.Targets) == 0 {
			continue
		}
		if len(ep.Targets) > 1 {
			log.Warnf("controld: %s %s has %d targets; a rule holds one, keeping %s", ep.RecordType, ep.DNSName, len(ep.Targets), ep.Targets[0])
		}
		profiles := p.cfg.DefaultProfiles
		if v, ok := ep.GetProviderSpecificProperty(ProfilesProperty); ok {
			profiles = SplitList(v)
		}
		if len(profiles) == 0 {
			log.Warnf("controld: skipping %s %s: no %s designator and no default profiles", ep.RecordType, ep.DNSName, ProfilesProperty)
			continue
		}
		for _, profile := range profiles {
			if len(p.cfg.Profiles) > 0 && !slices.Contains(p.cfg.Profiles, profile) {
				log.Warnf("controld: skipping %s %s for profile %q: not in the managed profile list", ep.RecordType, ep.DNSName, profile)
				continue
			}
			out = append(out, &endpoint.Endpoint{
				DNSName:       ep.DNSName,
				Targets:       endpoint.Targets{strings.TrimSuffix(ep.Targets[0], ".")},
				RecordType:    ep.RecordType,
				SetIdentifier: profile,
				Labels:        ep.Labels,
			})
		}
	}
	return out, nil
}

// supportedType also guards ApplyChanges: the TXT registry injects owner-marker
// TXT endpoints there, and Control D has no TXT rules. Run with --registry=noop.
func supportedType(t string) bool {
	return t == endpoint.RecordTypeA || t == endpoint.RecordTypeAAAA || t == endpoint.RecordTypeCNAME
}

// SplitList splits a comma-separated list, trimming blanks and dropping empty entries.
func SplitList(s string) []string {
	var out []string
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

type ruleKey struct{ profile, host string }

// edit accumulates the record-type level changes for one rule.
type edit struct {
	set map[string]string
	del map[string]bool
}

func (p *Provider) ApplyChanges(ctx context.Context, changes *plan.Changes) error {
	edits := map[ruleKey]*edit{}
	get := func(ep *endpoint.Endpoint) *edit {
		k := ruleKey{ep.SetIdentifier, hostname(ep.DNSName)}
		if edits[k] == nil {
			edits[k] = &edit{set: map[string]string{}, del: map[string]bool{}}
		}
		return edits[k]
	}
	var errs []error
	// UpdateOld is cleared first so a type change (A to CNAME) leaves no stale field behind.
	for _, ep := range slices.Concat(changes.Delete, changes.UpdateOld) {
		if supportedType(ep.RecordType) {
			get(ep).del[ep.RecordType] = true
		}
	}
	for _, ep := range slices.Concat(changes.Create, changes.UpdateNew) {
		if len(ep.Targets) == 0 || !supportedType(ep.RecordType) {
			continue
		}
		get(ep).set[ep.RecordType] = ep.Targets[0]
	}
	for k := range edits {
		if k.profile == "" {
			errs = append(errs, fmt.Errorf("controld: %s has no profile (SetIdentifier); run AdjustEndpoints first", k.host))
			delete(edits, k)
		}
	}

	existing := map[string]map[string]controld.Rule{}
	for _, k := range sortedKeys(edits) {
		if _, ok := existing[k.profile]; !ok {
			rules, err := p.api.ListRules(ctx, k.profile, rootFolder)
			if err != nil {
				errs = append(errs, softIfTemporary(err))
				if rateLimited(err) {
					break
				}
				existing[k.profile] = nil
				continue
			}
			m := make(map[string]controld.Rule, len(rules))
			for _, r := range rules {
				m[strings.ToLower(r.Hostname)] = r
			}
			existing[k.profile] = m
		}
		if existing[k.profile] == nil {
			continue
		}
		if err := p.applyOne(ctx, k, edits[k], existing[k.profile]); err != nil {
			errs = append(errs, softIfTemporary(fmt.Errorf("profile %s host %s: %w", k.profile, k.host, err)))
			// Remaining hostnames would be throttled too; the next sync retries them.
			if rateLimited(err) {
				break
			}
		}
	}
	return errors.Join(errs...)
}

func (p *Provider) applyOne(ctx context.Context, k ruleKey, e *edit, existing map[string]controld.Rule) error {
	cur, exists := existing[k.host]
	if exists && cur.Comment != p.cfg.OwnerComment {
		// Expected with hand-made rules; a hard error would crash-loop the controller.
		collisionsSkipped.WithLabelValues(k.profile).Inc()
		log.Warnf("controld: profile %s: %s already has a rule whose comment is not %q; leaving it untouched", k.profile, k.host, p.cfg.OwnerComment)
		return nil
	}
	state := map[string]string{}
	if exists {
		for _, ep := range ruleEndpoints(k.profile, cur) {
			state[ep.RecordType] = ep.Targets[0]
		}
	}
	for typ := range e.del {
		delete(state, typ)
	}
	for typ, t := range e.set {
		state[typ] = t
	}
	if state[endpoint.RecordTypeCNAME] != "" && (state[endpoint.RecordTypeA] != "" || state[endpoint.RecordTypeAAAA] != "") {
		return errors.New("CNAME cannot coexist with A/AAAA on the same hostname")
	}
	if len(state) == 0 {
		if !exists {
			return nil
		}
		return p.api.DeleteRule(ctx, k.profile, cur.Hostname)
	}
	rule := controld.Rule{Hostname: k.host, Do: controld.DoSpoof, Status: 1, Group: rootFolder, Comment: p.cfg.OwnerComment}
	rule.Via, rule.ViaV6 = ruleVia(state)
	if exists {
		// The API rejects an empty via and ignores an omitted one on PUT, so a
		// field can only be cleared by recreating the rule (verified live).
		if (cur.Via != "" && rule.Via == "") || (cur.ViaV6 != "" && rule.ViaV6 == "") {
			return p.recreate(ctx, k.profile, cur.Hostname, rule)
		}
		return p.api.ModifyRule(ctx, k.profile, rule)
	}
	return p.api.CreateRule(ctx, k.profile, rule)
}

// recreate replaces a rule by delete then create, which the API forces when a field
// must be cleared. Between the calls the hostname is unspoofed, so a failed create
// is retried once (after Retry-After, capped) and a final failure is counted and
// reported as soft: the next sync sees no rule and creates it.
func (p *Provider) recreate(ctx context.Context, profile, host string, rule controld.Rule) error {
	if err := p.api.DeleteRule(ctx, profile, host); err != nil {
		return err
	}
	err := p.api.CreateRule(ctx, profile, rule)
	if err != nil && ctx.Err() == nil && retryable(err) {
		if p.sleep(ctx, retryDelay(err)) == nil {
			err = p.api.CreateRule(ctx, profile, rule)
		}
	}
	if err == nil {
		return nil
	}
	recreateFailed.WithLabelValues(profile).Inc()
	log.Errorf("controld: profile %s: deleted the rule for %s but could not recreate it: %v; the next sync retries", profile, host, err)
	return extprovider.NewSoftError(fmt.Errorf("rule for %s deleted but not recreated: %w", host, err))
}

// retryable is true for transport failures and temporary API errors, not 4xx.
func retryable(err error) bool {
	var ae *controld.APIError
	return !errors.As(err, &ae) || ae.Temporary()
}

func retryDelay(err error) time.Duration {
	var ae *controld.APIError
	if errors.As(err, &ae) {
		if s, convErr := strconv.Atoi(ae.RetryAfter); convErr == nil && s >= 0 {
			return min(time.Duration(s)*time.Second, maxRetryWait)
		}
	}
	return time.Second
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func sortedKeys(m map[ruleKey]*edit) []ruleKey {
	keys := make([]ruleKey, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b ruleKey) int {
		if c := strings.Compare(a.profile, b.profile); c != 0 {
			return c
		}
		return strings.Compare(a.host, b.host)
	})
	return keys
}

func hostname(dns string) string { return strings.ToLower(strings.TrimSuffix(dns, ".")) }

func rateLimited(err error) bool {
	var ae *controld.APIError
	return errors.As(err, &ae) && ae.RateLimited()
}

func softIfTemporary(err error) error {
	var ae *controld.APIError
	if errors.As(err, &ae) && ae.Temporary() {
		return extprovider.NewSoftError(err)
	}
	return err
}
