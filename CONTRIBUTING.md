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

Also keep the import boundary clean (the output must be empty); see the README for the command.

Live tests need a real token and a scratch profile and are excluded by default (`-tags live`). They create and delete
probe rules and clean up after themselves. Never commit tokens, profile IDs or real hostnames: use `abc1234x` and
`example.com` in docs, examples and tests.

## Releases

Merging the release-please PR tags the release and publishes the image to ghcr (signed with cosign). Do not edit
`CHANGELOG.md` or the version by hand.

After testing a release against an ExternalDNS version, add a row to the compatibility table in the README.

`hack/render-examples.sh` renders the Helm examples (needs `helm`, `yq` and `EXTERNAL_DNS_CHART_VERSION`; CI runs it).
