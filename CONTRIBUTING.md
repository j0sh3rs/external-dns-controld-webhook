# Contributing

## Workflow

`main` only accepts pull requests, and `test` and `lint` must pass. Branch, open a PR, squash-merge.

**PR titles must be [Conventional Commits](https://www.conventionalcommits.org/)** (`fix(controld): ...`,
`feat(server): ...`, `docs: ...`, `chore(deps): ...`). The squashed title feeds release-please: `fix` bumps the patch
version, `feat` the minor version (pre-1.0), and `!` or a `BREAKING CHANGE` footer the major. A `pr-title` check enforces it.

## Before you push

```bash
go build ./... && go vet ./... && go test -race ./...
golangci-lint run ./...
```

New behaviour and bug fixes ship with tests. Parsers of untrusted input also get a Go fuzz test; to run one:

```bash
go test -run '^$' -fuzz '^FuzzReconcile$' -fuzztime 30s ./internal/provider
```

Also keep the import boundary clean (the output must be empty); see the README for the command.

Live tests need a real token and a scratch profile and are excluded by default (`-tags live`). They create and delete
probe rules and clean up after themselves. Never commit tokens, profile IDs or real hostnames: use `abc1234x` and
`example.com` in docs, examples and tests.

## Code review

Code review requirements live in
[the ADR](docs/adr/0002-code-review-requirements.md): what a review must
establish, how heavy the review is, and who approves. Today the author merges
their own change after reviewing it; the rules are written for the day a
second reviewer exists.

## Quality checks

| Kind | Tool | When | Results |
| ---- | ---- | ---- | ------- |
| Static | `go vet`, `golangci-lint` (with `gosec`, `errorlint`, `bodyclose`) | every PR | `ci` checks |
| Static, security | CodeQL (Go and Actions) | every PR, `main`, weekly | code scanning |
| Static, dependencies | `govulncheck`, image scan | every PR, weekly | `ci` checks |
| Dynamic | tests with the race detector and assertions | every PR | `ci` checks |
| Dynamic | Go fuzzing, 30s per target | every PR, weekly | `fuzz` checks |

Fix confirmed findings of medium severity or higher before the next release.

## Releases

Merging the release-please PR tags the release and publishes the image to ghcr (signed with cosign). Do not edit
`CHANGELOG.md` or the version by hand. The GitHub release stays a draft until the image job has attached its
provenance; if that job fails, re-run it.

After testing a release against an ExternalDNS version, add a row to the compatibility table in the README.

`hack/render-examples.sh` renders the Helm examples (needs `helm`, `yq` and `EXTERNAL_DNS_CHART_VERSION`; CI runs it).
