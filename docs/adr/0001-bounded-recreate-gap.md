# Bound the recreate gap with one retry

Control D cannot clear `via` or `via_v6` on an existing rule (a PUT ignores an omitted field and the API rejects an empty one), so clearing a field means deleting the rule and creating it again. Between those calls the hostname has no rule and resolves upstream. We retry the create once (waiting `Retry-After`, capped at 5 seconds, not on 4xx), and count and log a final failure; the next sync recreates the rule.

## Considered Options

- **Leave a stale field instead of recreating.** Rejected: a deleted AAAA would keep answering, which is a wrong DNS answer rather than a missing one.
- **Treat the create like every other write and stop the sync on the first 429.** Rejected for this one write: it is the only write whose failure removes a working rule, so it gets a single bounded retry. All other writes still stop on the first 429.
- **Make the replacement atomic.** Not possible with this API: the hostname is the rule's primary key.

## Consequences

A gap of up to one sync interval remains if both attempts fail or the process is killed. `controld_recreate_failed_total{profile}` is the signal to alert on.
