# Assurance

What the project claims about its own security, and the evidence behind each claim. This document does not restate
the quality-checks matrix (see [contributing](../CONTRIBUTING.md#quality-checks)) or the test policy; it lists the
claims and where they are verified.

## Claims and evidence

| Claim | Evidence |
| ----- | -------- |
| The webhook only reads, changes or deletes rules that carry its owner comment; a rule with another comment is left alone. | Provider tests: `TestRefusesToOverwriteForeignRule` (a foreign rule is never overwritten, and a collision is a warning, not an error), `TestRecordsIgnoresForeignRules` (a rule with another comment is not reported and not deleted). |
| The token only travels in the `Authorization` header, to the configured base URL. | `internal/controld` sends it as a header on every request; `TestAuthorizationHeaderIsSent` asserts the header; metric labels are only `method` and `code`, and `APIError.Error()` prints the status, code and message, never the token. |
| The API URL must be https, except for loopback. | `ValidateBaseURL` rejects anything else at startup; `TestValidateBaseURL` and `FuzzValidateBaseURL` cover it. |
| The webhook does not take instructions from the data it reads. | The comment on a rule says the webhook may change the rule; a rule with a different comment is never touched. See [`reference`](reference.md#ownership) and the [ownership explanation](explanation-ownership.md). |
| A rule that is missing, disabled or changed by someone else is recreated on the next sync. | Provider tests cover the cases against the mock only; the rewrite has not been observed against the live API. The live smoke test (`-tags live`) is opt-in and needs a real token. |

## Known gaps

- The recreate gap: a delete that is not followed by a create leaves the hostname unspoofed until the next sync.
  `controld_recreate_failed_total` is the signal to alert on. See the [ADR](adr/0001-bounded-recreate-gap.md).
- The webhook has no authentication of its own. Anything that can reach `WEBHOOK_LISTEN` can change DNS rules,
  so keep it on localhost (sidecar) or restrict it with a NetworkPolicy. See [`reference`](reference.md#health-and-metrics).
- The webhook does no backoff beyond `Retry-After`; a 429 stops the sync, and the next sync retries.
- The rate limits and the rule limit are not documented by Control D, so the webhook cannot pre-check them.

## Reporting

See [SECURITY.md](../SECURITY.md).