# Architecture

## Overview

The webhook is a small Go HTTP server that translates ExternalDNS's records API
into Control D custom rules. It runs as a sidecar container next to
`external-dns`: ExternalDNS talks to it over HTTP on `127.0.0.1:8888` (see
[`reference`](reference.md#environment-variables) for the env vars), and the
webhook talks to the Control D API over HTTPS.

```
external-dns  ──HTTP──▶  webhook  ──HTTPS──▶  api.controld.com
 (planner)               (this repo)           (custom rules)
```

## Packages

| Package | Role |
| ------- | ---- |
| `internal/controld` | Control D API client: one method per endpoint, `Rule` and `Profile` types, `APIError` with `Temporary()`, `RateLimited()`, `RuleExists()` |
| `internal/provider` | The `provider.Provider` implementation: lists rules per profile, maps records to rules, applies changes, handles collisions |
| `internal/server` | The HTTP contract ExternalDNS calls: `POST /records`, `GET /`, `POST /adjustendpoints`, plus `/healthz`, `/readyz`, `/metrics` on a separate port |
| `main` | Wires the packages, reads env vars, serves, and drains in-flight changes on shutdown |

## Request flow

1. ExternalDNS POSTs to `/records` with the records it wants.
2. The provider lists the rules in each managed profile, and compares them with the desired state.
3. For each profile, the provider creates, updates, or deletes the rules; the comment on each rule is
   `CONTROLD_OWNER_COMMENT`.
4. The result is returned to ExternalDNS, which updates its own records.

The health and metrics port serves `/healthz`, `/readyz` and `/metrics` on `HEALTH_LISTEN` (default `:8080`),
separate from the webhook port so the webhook can stay bound to localhost. `/readyz` calls `GET /profiles`
and caches the answer for 30 seconds, so a revoked token shows as NotReady instead of silent retries.

## Design decisions

- **Ownership is the rule comment.** Control D has no TXT type, so the webhook cannot write a registry record.
  Each rule it manages carries a comment equal to `CONTROLD_OWNER_COMMENT`, and only rules with that exact comment
  are read, changed or deleted. Hand-made rules are left alone. See [why](explanation-ownership.md).
- **Rules live at the profile root.** A rule inside a folder resolves with the folder's action, not its own, and
  folders cannot hold per-host targets. See [why](explanation-ownership.md).
- **`--registry=noop` is required.** The webhook is the registry; there is no TXT record to write.
- **Deleting and recreating is not atomic.** Clearing a field means delete then create; the recreate gap is
  bounded by one retry. See the [ADR](adr/0001-bounded-recreate-gap.md).
- **The webhook takes instructions from the API, not the data.** A rule's comment says the webhook may change the
  rule; a hand-made rule with the same comment is adopted, which is why the owner comment is an owner ID and why
  instances sharing an account use different values.

## Trust boundaries

| Boundary | What crosses it |
| -------- | --------------- |
| Kubernetes → webhook | Records from resources, via the annotation; the webhook never reads Kubernetes itself |
| Webhook → Control D API | The token (from the environment) and the rule changes |
| Control D API → webhook | Rule state, which the webhook treats as data, never as instructions |

## What the webhook does not do

- It does not run its own DNS; it only changes Control D rules.
- It does not cache rule state between syncs beyond the `/readyz` answer.
- It does not back off beyond `Retry-After`; rate limits and the rule limit are not documented by Control D.