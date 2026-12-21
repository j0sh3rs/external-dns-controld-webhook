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

// Package controld is a minimal client for the Control D custom-rules API
// (https://docs.controld.com/reference).
package controld

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Rule actions ("do").
const (
	DoBlock    = 0
	DoBypass   = 1
	DoSpoof    = 2
	DoRedirect = 3
)

// Rule is one custom rule. Hostname is the rule's primary key within a profile.
type Rule struct {
	Hostname string
	Do       int
	Status   int
	Via      string
	ViaV6    string
	Group    int
	Comment  string
}

type Profile struct {
	PK   string `json:"PK"`
	Name string `json:"name"`
}

// APIError is a non-successful API response.
type APIError struct {
	Status int
	// Code is Control D's own error number, zero if the response carried none.
	Code    int
	Message string
	// RetryAfter is the Retry-After header of a throttled response, if any.
	RetryAfter string
}

func (e *APIError) Error() string {
	if e.RetryAfter != "" {
		return fmt.Sprintf("controld api: status %d (retry after %s): %s", e.Status, e.RetryAfter, e.Message)
	}
	return fmt.Sprintf("controld api: status %d: %s", e.Status, e.Message)
}

// RateLimited reports a 429, after which further requests in the same sync would only be throttled too.
func (e *APIError) RateLimited() bool { return e.Status == http.StatusTooManyRequests }

// RuleExists reports a create for a hostname that already has a rule, possibly in a folder.
func (e *APIError) RuleExists() bool { return e.Status == http.StatusBadRequest && e.Code == 40003 }

// Temporary reports whether retrying on a later sync may succeed.
func (e *APIError) Temporary() bool {
	return e.Status == http.StatusTooManyRequests || e.Status >= 500
}

type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

func NewClient(baseURL, token string, hc *http.Client) *Client {
	if hc == nil {
		hc = http.DefaultClient
	}
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), token: token, http: hc}
}

var apiRequests = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "controld_api_requests_total",
	Help: "Control D API requests by method and HTTP status (\"error\" when no response arrived).",
}, []string{"method", "code"})

type envelope struct {
	Success bool            `json:"success"`
	Body    json.RawMessage `json:"body"`
	Error   *struct {
		Message string `json:"message"`
		Code    int    `json:"code"`
	} `json:"error"`
}

func (c *Client) do(ctx context.Context, method, path string, form url.Values, out any) error {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		apiRequests.WithLabelValues(method, "error").Inc()
		return err
	}
	apiRequests.WithLabelValues(method, strconv.Itoa(resp.StatusCode)).Inc()
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	var env envelope
	jsonErr := json.Unmarshal(raw, &env)
	if resp.StatusCode < 200 || resp.StatusCode > 299 || (jsonErr == nil && !env.Success) {
		msg := strings.TrimSpace(string(raw))
		if jsonErr == nil && env.Error != nil && env.Error.Message != "" {
			msg = env.Error.Message
		}
		if len(msg) > 256 {
			msg = msg[:256]
		}
		apiErr := &APIError{Status: resp.StatusCode, Message: msg, RetryAfter: resp.Header.Get("Retry-After")}
		if jsonErr == nil && env.Error != nil {
			apiErr.Code = env.Error.Code
		}
		return apiErr
	}
	if out == nil {
		return nil
	}
	// A 2xx with an unparseable body must not read as an empty list: the planner would treat every rule as missing.
	if jsonErr != nil {
		return fmt.Errorf("controld api: unparseable response: %w", jsonErr)
	}
	return json.Unmarshal(env.Body, out)
}

func (c *Client) ListProfiles(ctx context.Context) ([]Profile, error) {
	var out struct {
		Profiles []Profile `json:"profiles"`
	}
	if err := c.do(ctx, http.MethodGet, "/profiles", nil, &out); err != nil {
		return nil, err
	}
	return out.Profiles, nil
}

func (c *Client) ListRules(ctx context.Context, profile string, folder int) ([]Rule, error) {
	var out struct {
		Rules []struct {
			PK      string `json:"PK"`
			Group   int    `json:"group"`
			Comment string `json:"comment"`
			Action  struct {
				Do     int    `json:"do"`
				Via    string `json:"via"`
				ViaV6  string `json:"via_v6"`
				Status int    `json:"status"`
			} `json:"action"`
		} `json:"rules"`
	}
	path := fmt.Sprintf("/profiles/%s/rules/%d", url.PathEscape(profile), folder)
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	rules := make([]Rule, 0, len(out.Rules))
	for _, r := range out.Rules {
		rules = append(rules, Rule{Hostname: r.PK, Do: r.Action.Do, Status: r.Action.Status, Via: r.Action.Via, ViaV6: r.Action.ViaV6, Group: r.Group, Comment: r.Comment})
	}
	return rules, nil
}

func ruleForm(r Rule) url.Values {
	form := url.Values{
		"do":          {strconv.Itoa(r.Do)},
		"status":      {strconv.Itoa(r.Status)},
		"group":       {strconv.Itoa(r.Group)},
		"comment":     {r.Comment},
		"hostnames[]": {r.Hostname},
	}
	// The live API rejects an empty "via" (400), so empty fields are omitted.
	if r.Via != "" {
		form.Set("via", r.Via)
	}
	if r.ViaV6 != "" {
		form.Set("via_v6", r.ViaV6)
	}
	return form
}

func (c *Client) CreateRule(ctx context.Context, profile string, r Rule) error {
	return c.do(ctx, http.MethodPost, "/profiles/"+url.PathEscape(profile)+"/rules", ruleForm(r), nil)
}

func (c *Client) ModifyRule(ctx context.Context, profile string, r Rule) error {
	return c.do(ctx, http.MethodPut, "/profiles/"+url.PathEscape(profile)+"/rules", ruleForm(r), nil)
}

func (c *Client) DeleteRule(ctx context.Context, profile, hostname string) error {
	return c.do(ctx, http.MethodDelete, "/profiles/"+url.PathEscape(profile)+"/rules/"+url.PathEscape(hostname), nil, nil)
}
