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
	if bad := unlisted(cfg.DefaultProfiles, cfg.Profiles); len(bad) > 0 {
		return nil, fmt.Errorf("default profiles %v are not in the managed profile list", bad)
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
		return nil, err
	}
	var out []*endpoint.Endpoint
	for _, profile := range profiles {
		rules, err := p.api.ListRules(ctx, profile, rootFolder)
		if err != nil {
			return nil, err
		}
		for _, r := range rules {
			if r.Comment == p.cfg.OwnerComment {
				out = append(out, ruleEndpoints(profile, r)...)
			}
		}
	}
	return out, nil
}

func ruleEndpoints(profile string, r controld.Rule) []*endpoint.Endpoint {
	var out []*endpoint.Endpoint
	for _, t := range ruleTargets(r) {
		ep := endpoint.NewEndpoint(r.Hostname, t.typ, t.value)
		ep.SetIdentifier = profile
		out = append(out, ep)
	}
	return out
}

// AdjustEndpoints expands every candidate into one endpoint per target profile
// and strips what Control D cannot represent (TTLs, extra targets, other types).
//
// A bad designator fails the whole call, so ExternalDNS changes nothing: skipping
// the endpoint would delete its record, and falling back to the defaults would
// write to profiles nobody asked for.
func (p *Provider) AdjustEndpoints(eps []*endpoint.Endpoint) ([]*endpoint.Endpoint, error) {
	var out []*endpoint.Endpoint
	var errs []error
	for _, ep := range eps {
		if ep == nil { // a JSON null from the webhook request
			continue
		}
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
		profiles, err := p.designated(ep)
		if err != nil {
			errs = append(errs, fmt.Errorf("controld: %s %s: %w", ep.RecordType, ep.DNSName, err))
			continue
		}
		if len(profiles) == 0 {
			log.Warnf("controld: skipping %s %s: no %s designator and no default profiles", ep.RecordType, ep.DNSName, ProfilesProperty)
			continue
		}
		for _, profile := range profiles {
			out = append(out, &endpoint.Endpoint{
				DNSName:       ep.DNSName,
				Targets:       endpoint.Targets{strings.TrimSuffix(ep.Targets[0], ".")},
				RecordType:    ep.RecordType,
				SetIdentifier: profile,
				Labels:        ep.Labels,
			})
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return out, nil
}

// designatorPrefix is the start of every property this webhook owns. Other
// webhooks' annotations on the same resource arrive too and are left alone.
const designatorPrefix = "webhook/controld-"

// designated returns the profiles ep is to be written to. A misspelling before
// "controld-" cannot be detected: ExternalDNS never forwards it.
func (p *Provider) designated(ep *endpoint.Endpoint) ([]string, error) {
	for _, prop := range ep.ProviderSpecific {
		if strings.HasPrefix(prop.Name, designatorPrefix) && prop.Name != ProfilesProperty {
			return nil, fmt.Errorf("unknown property %q, did you mean %q", prop.Name, ProfilesProperty)
		}
	}
	v, ok := ep.GetProviderSpecificProperty(ProfilesProperty)
	if !ok {
		return p.cfg.DefaultProfiles, nil
	}
	profiles := SplitList(v)
	if len(profiles) == 0 {
		return nil, fmt.Errorf("%s is empty", ProfilesProperty)
	}
	if bad := unlisted(profiles, p.cfg.Profiles); len(bad) > 0 {
		return nil, fmt.Errorf("profiles %v are not in the managed profile list", bad)
	}
	return profiles, nil
}

// unlisted returns the profiles missing from allowed; an empty allowed list permits all.
func unlisted(profiles, allowed []string) []string {
	if len(allowed) == 0 {
		return nil
	}
	var bad []string
	for _, profile := range profiles {
		if !slices.Contains(allowed, profile) {
			bad = append(bad, profile)
		}
	}
	return bad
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

// ApplyChanges errors are plain: the webhook server turns any error into HTTP 500,
// which ExternalDNS treats as retryable, so a soft/hard split cannot cross that seam.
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
		if ep != nil && supportedType(ep.RecordType) {
			get(ep).del[ep.RecordType] = true
		}
	}
	for _, ep := range slices.Concat(changes.Create, changes.UpdateNew) {
		if ep == nil || len(ep.Targets) == 0 || !supportedType(ep.RecordType) {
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
				errs = append(errs, err)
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
			errs = append(errs, fmt.Errorf("profile %s host %s: %w", k.profile, k.host, err))
			// Remaining hostnames would be throttled too; the next sync retries them.
			if rateLimited(err) {
				break
			}
		}
	}
	return errors.Join(errs...)
}

// applyOne performs the action reconcile chose; it owns every API call, metric and log line.
func (p *Provider) applyOne(ctx context.Context, k ruleKey, e *edit, existing map[string]controld.Rule) error {
	var cur *controld.Rule
	if r, ok := existing[k.host]; ok {
		cur = &r
	}
	act, err := reconcile(p.cfg.OwnerComment, k.host, cur, e)
	if err != nil {
		return err
	}
	switch act.kind {
	case actLeave:
		// Expected with hand-made rules; failing the sync would only repeat the error.
		collisionsSkipped.WithLabelValues(k.profile).Inc()
		log.Warnf("controld: profile %s: %s already has a rule whose comment is not %q; leaving it untouched", k.profile, k.host, p.cfg.OwnerComment)
	case actCreate:
		err := p.api.CreateRule(ctx, k.profile, act.rule)
		// Only here: after a recreate's delete the same answer means our record is gone.
		var ae *controld.APIError
		if errors.As(err, &ae) && ae.RuleExists() {
			collisionsSkipped.WithLabelValues(k.profile).Inc()
			log.Warnf("controld: profile %s: %s already has a rule outside the top level (a folder); leaving it untouched", k.profile, k.host)
			return nil
		}
		return err
	case actModify:
		return p.api.ModifyRule(ctx, k.profile, act.rule)
	case actRecreate:
		return p.recreate(ctx, k.profile, cur.Hostname, act.rule)
	case actDelete:
		return p.api.DeleteRule(ctx, k.profile, cur.Hostname)
	case actNone:
	}
	return nil
}

// recreate replaces a rule by delete then create, which the API forces when a field
// must be cleared. Between the calls the hostname is unspoofed, so a failed create
// is retried once (after Retry-After, capped); a final failure is counted and logged,
// and the next sync sees no rule and creates it. See docs/adr/0001-bounded-recreate-gap.md.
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
	return fmt.Errorf("rule for %s deleted but not recreated: %w", host, err)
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
