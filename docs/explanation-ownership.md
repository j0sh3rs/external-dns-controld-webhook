# Why ownership is a rule comment

ExternalDNS must only delete what it created. Normally the TXT registry proves that by writing a TXT record next to
each record. Control D custom rules have no TXT type, so the webhook needs another marker.

## Folders do not work

The first design put managed rules in an `external-dns` folder per profile. Checked against a live account, a rule
inside a folder resolves with the **folder's** action:

- A folder with a BYPASS action made the rule return an empty answer, not its own target.
- A SPOOF folder needs a single `via`, which then applies to every rule in it. Per-host targets are impossible.

Managed rules therefore must live at the profile root, where each rule's own `do`/`via` governs resolution.

## The comment is the marker

Each managed rule carries a comment equal to `CONTROLD_OWNER_COMMENT`. The provider:

- lists only root rules with that exact comment, so ExternalDNS never sees hand-made rules and cannot delete them;
- checks before every write, and leaves a same-hostname rule with another comment untouched, logging a warning.

Only SPOOF rules that are enabled count as records. A managed rule that someone disabled or changed to another
action is treated as absent, which has two consequences: the next sync recreates it as an enabled SPOOF rule, and, if
nothing declares the hostname any more, it is never deleted. The first is the webhook asserting desired state; the
second is the cost of not reading rules it cannot represent. Both are covered by tests against the mock only; the
rewrite has not been observed against the live API.

The comment doubles as an owner ID: instances sharing an account use different values and never claim each other's rules.
Skipping a collision is a warning, not an error: a collision lasts until someone resolves it, and failing every sync
for it would hide later failures. Alert on `controld_collisions_skipped_total` instead.

## Why `--registry=noop`

With the TXT registry ExternalDNS would try to write TXT records the API cannot hold. The webhook ignores TXT changes
defensively, but ownership then cannot be tracked through ExternalDNS, so the `noop` registry is required and the
comment does the work instead.

## Profiles are `SetIdentifier`s

A hostname can point at different targets in different profiles. ExternalDNS has no notion of profiles, but it does
model per-record variants through `SetIdentifier`, so each profile maps to one.

## Non-atomic edge

Control D rejects an empty `via` and ignores an omitted field on update. Clearing just the A or just the AAAA target
therefore deletes and recreates the rule; there is a brief window with no rule.
