# Reference

## Environment variables

| Variable                    | Default                    | Meaning                                                                 |
| --------------------------- | -------------------------- | ----------------------------------------------------------------------- |
| `CONTROLD_API_TOKEN`        | required                   | API token with write access. Environment only, never logged.            |
| `CONTROLD_API_URL`          | `https://api.controld.com` | API base URL; must be https (http only for loopback), else startup fails |
| `CONTROLD_PROFILES`         | all profiles on account    | Allow-list of profile IDs the webhook may manage                        |
| `CONTROLD_DEFAULT_PROFILES` | none                       | Profiles for endpoints without the annotation                           |
| `CONTROLD_OWNER_COMMENT`    | `managed by external-dns`  | Rule comment marking managed rules (max 64 chars, exact match)          |
| `CONTROLD_DOMAIN_FILTER`    | none                       | Comma-separated domains the webhook may manage                          |
| `WEBHOOK_LISTEN`            | `127.0.0.1:8888`           | Webhook address. Use `0.0.0.0:8888` only if another pod calls it.       |
| `HEALTH_LISTEN`             | `:8080`                    | Address for `/healthz`, `/readyz` and `/metrics`                        |

The process exits at startup if `CONTROLD_API_TOKEN` is empty.

## Health and metrics

Served on `HEALTH_LISTEN` (default `:8080`), separate from the webhook port.

| Path        | Meaning                                                                                              |
| ----------- | ---------------------------------------------------------------------------------------------------- |
| `/healthz`  | Liveness: 200 while the process runs                                                                 |
| `/readyz`   | Readiness: 200 if `GET /profiles` succeeds, else 503. Cached for 30 seconds; the cause is only logged |
| `/metrics`  | Prometheus metrics                                                                                   |

Use `/readyz` only as a `readinessProbe`. It depends on the Control D API, so wiring it to liveness would make the
kubelet restart-loop the pod during a Control D outage. Metrics are never labelled by hostname (hostnames come from
user-controlled resources and would be unbounded); profile IDs are bounded by your allow-list.

| Metric                                | Labels         | Meaning                                                                  |
| ------------------------------------- | -------------- | ------------------------------------------------------------------------ |
| `controld_api_requests_total`         | `method`, `code` | Control D API requests; `code` is `error` when no response arrived     |
| `controld_recreate_failed_total`      | `profile`      | A rule was deleted to clear a field but could not be recreated (retried once first). The hostname is unspoofed until the next sync. Alert on any increase. |
| `controld_collisions_skipped_total`   | `profile`      | Hostnames skipped because a hand-made or foreign rule already exists. Alert on any increase. |

## ExternalDNS settings

| Setting             | Required value | Why                                                        |
| ------------------- | -------------- | ---------------------------------------------------------- |
| `--registry`        | `noop`         | Control D has no TXT rules; ownership is the rule comment  |
| `--policy`          | `sync`         | Needed for deletes (`upsert-only` never removes rules)     |
| `provider.name`     | `webhook`      |                                                            |

## Annotation

`external-dns.kubernetes.io/webhook-controld-profiles: "<id>[,<id>...]"` selects profiles for that resource.
IDs are the `PK` values from `GET /profiles`.

The prefix is ExternalDNS's annotation prefix (`--annotation-prefix`, default `external-dns.kubernetes.io/`).
ExternalDNS releases before v0.22.0 used `external-dns.alpha.kubernetes.io/`; newer ones ignore that prefix unless run
with `--enable-legacy-annotation-prefix`. An ignored annotation is silent: the endpoint falls back to
`CONTROLD_DEFAULT_PROFILES`, or is skipped if that is unset.

The webhook rejects the whole sync, changing nothing, when a resource has an unknown `webhook-controld-*` annotation,
an empty profile list, or a profile missing from `CONTROLD_PROFILES`. The log names the hostname; updates resume once
it is fixed. It cannot detect a typo before `controld-` (such as `webhok-controld-profiles`): ExternalDNS never
forwards it. Startup fails if `CONTROLD_DEFAULT_PROFILES` names a profile missing from `CONTROLD_PROFILES`.

## Record mapping

Every record is a root **SPOOF** rule (`do=2`, `status=1`) whose comment is `CONTROLD_OWNER_COMMENT`.

| ExternalDNS record | Rule field        |
| ------------------ | ----------------- |
| `A`                | `via` (IPv4)      |
| `AAAA`             | `via_v6`          |
| `CNAME`            | `via` (hostname)  |

- Profiles are modelled as ExternalDNS `SetIdentifier`s.
- One rule per hostname per profile, so one target per record type. Extra targets are dropped with a warning.
- `CNAME` cannot coexist with `A`/`AAAA` on the same hostname.
- TTLs are ignored. `TXT` and other types are skipped.
- Wildcard hostnames (`*.example.com`) are supported.
- Removing only the A or only the AAAA target recreates the rule (delete then create, not atomic) because the API
  rejects an empty `via` and ignores an omitted field on update.

## Ownership

Managed = root rule with comment exactly equal to `CONTROLD_OWNER_COMMENT`. Only those are listed, updated or deleted.
Instances sharing a Control D account need different comments, or they delete each other's records.
Alert rules: [examples/alerts.yaml](../examples/alerts.yaml).
A hostname that has a rule with a different comment is skipped with a warning; the sync does not fail.
See [explanation](explanation-ownership.md).

## Errors

The webhook answers any provider error with HTTP 500, which ExternalDNS treats as retryable. Permanent problems
(unknown profile, revoked token) are retried every sync, not fatal. `429` and `5xx` from Control D are classified
retryable. After a `429` the webhook stops writing for that sync (the next sync retries the rest) and logs the
`Retry-After` value. Rate limits and the rule limit are not documented by Control D; the webhook does no backoff
beyond that. Hostname collisions are warnings, not errors.

## Control D API used

| Call                                     | Purpose                          |
| ---------------------------------------- | -------------------------------- |
| `GET /profiles`                          | List profiles                    |
| `GET /profiles/{id}/rules/{folder}`      | List rules (root is folder `0`)  |
| `POST /profiles/{id}/rules`              | Create rule                      |
| `PUT /profiles/{id}/rules`               | Update rule                      |
| `DELETE /profiles/{id}/rules/{hostname}` | Delete rule (wildcards too)      |

## Verification status

Verified live (one account, `go test -tags live`, DoH queries against the profile resolver):

- The rule list endpoint is not paginated: the documented parameters are only the profile and folder, and
  `page`, `limit`, `per_page` and `offset` query parameters are ignored (19 rules returned either way). One list call
  returns every rule.
- Create, update, partial delete and full delete of A+AAAA; `via_v6` and `comment` read back.
- Wildcard create, read back and delete by hostname.
- Root SPOOF rules resolve to the configured IP, including RFC1918 addresses.
- A rule inside a folder resolves to the **folder's** action, not its own. A BYPASS folder returned an empty answer.

Not verified:

- Whether a POST can overwrite a top-level rule. A hostname with a rule in a folder is refused (verified live:
  `400`, code `40003`), and the provider treats that as a collision.
- Whether a hand-made rule can carry an IPv6 `via`; the provider would read it as `AAAA`.
