# Security policy

## Reporting a vulnerability

Please report suspected vulnerabilities privately through GitHub's
[private vulnerability reporting](https://github.com/j0sh3rs/external-dns-controld-webhook/security/advisories/new)
rather than a public issue. Include the version, what you observed and, if you can, how to reproduce it.

You should get a first response within 14 days. Once a report is confirmed, the fix ships in a new release and is
disclosed in a GitHub security advisory that credits you, unless you prefer otherwise.

## Scope

This webhook holds a Control D API token with write access to your profiles. The areas that matter most:

- the token never leaving the process (it is read from the environment only and is not logged);
- the webhook only reading, changing or deleting rules that carry its owner comment;
- the webhook listening on `127.0.0.1:8888` by default, with no authentication of its own: anything that can reach
  `WEBHOOK_LISTEN` can change DNS rules, so keep it on localhost (sidecar) or restrict it with a NetworkPolicy.

Supported versions: the latest release.
