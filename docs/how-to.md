# How-to guides

## Publish a record to several profiles

Comma-separate profile IDs in the annotation:

```yaml
external-dns.kubernetes.io/webhook-controld-profiles: "abc1234x,def5678y"
```

Each profile gets its own rule, so the same hostname may hold different targets in different profiles
(see [examples/multi-profile-ingress.yaml](../examples/multi-profile-ingress.yaml)).

## Use a default profile

Set `CONTROLD_DEFAULT_PROFILES=abc1234x` on the webhook container. Resources without the annotation go there.
If neither is set, the endpoint is skipped.

## Restrict which profiles the webhook may touch

Set `CONTROLD_PROFILES=abc1234x,def5678y`. Unset means every profile on the account.
Combine with `CONTROLD_DOMAIN_FILTER=example.com` (and ExternalDNS `--domain-filter`) to limit hostnames.

## Run several instances against one Control D account

Give each webhook a different `CONTROLD_OWNER_COMMENT` (max 64 characters), for example `managed by external-dns/prod`
and `managed by external-dns/staging`. This is required even when they use different profiles: with `CONTROLD_PROFILES`
unset every instance reads every profile, and with the same comment each deletes the records the others created.

## Publish internal Gateway API routes only

Use [examples/external-dns-values-gateway.yaml](../examples/external-dns-values-gateway.yaml) with
[examples/httproute.yaml](../examples/httproute.yaml). `--gateway-name` and `--gateway-namespace` limit the instance to your internal Gateway,
and a list in `CONTROLD_DEFAULT_PROFILES` publishes each name to every profile in it.

## A record never appears

1. Read the webhook logs: `kubectl -n external-dns logs deploy/external-dns -c webhook`.
2. `already has a rule whose comment is not "..."` means a hand-made rule (or another owner's) exists on that hostname
   in that profile. The provider logs it every sync and leaves the rule alone. Delete or rename the rule in the Control D
   dashboard, or change the Kubernetes hostname.
3. Nothing in the logs: check the endpoint has a profile, via the annotation or `CONTROLD_DEFAULT_PROFILES`.
4. Repeated 500s: a permanent error (unknown profile ID, revoked token) is retried every sync. See
   [errors](reference.md#errors).

## Stop managing a rule, or disable one temporarily

Do not edit a managed rule's action or enabled state in the Control D dashboard. A rule that carries the owner comment
but is disabled, or is no longer a SPOOF rule, is not reported to ExternalDNS, so the next sync sees the hostname as
missing and rewrites the rule: SPOOF, enabled, with the Kubernetes target. Your edit is reverted.

To stop the webhook managing a rule, change its comment in the dashboard. It is then a hand-made rule: the webhook
leaves it alone and, while a Kubernetes resource still declares the hostname, logs a collision warning every sync.
To remove the record, delete the Kubernetes resource instead.

A disabled managed rule whose Kubernetes resource is gone is also not reported, so it is never deleted. Remove it by
hand in the dashboard.

## Adopt an existing hand-made rule

The provider will not overwrite it. Edit the rule's comment in the Control D dashboard to exactly your
`CONTROLD_OWNER_COMMENT`; the next sync then manages it, **including deleting it** if no source declares the hostname.

## Remove a leftover `external-dns` folder

Earlier versions created an `external-dns` folder per profile. The current version never reads or writes folders, and
the API has no known folder delete, so remove any leftover folder in the Control D dashboard (operator action).
Rules placed inside it by hand take the folder's action, not their own.

## Run the live smoke test

```bash
CONTROLD_API_TOKEN=... CONTROLD_LIVE_PROFILE=abc1234x go test -tags live -count=1 ./internal/provider
```

Use a scratch profile. The tests create and delete probe rules under `example.com` hostnames.
