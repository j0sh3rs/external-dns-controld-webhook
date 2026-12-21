# external-dns-controld-webhook

An out-of-tree [ExternalDNS webhook provider](https://kubernetes-sigs.github.io/external-dns/latest/docs/tutorials/webhook-provider/)
that publishes Kubernetes hostnames as [Control D custom rules](https://docs.controld.com/docs/custom-rules), per profile.
Works with private targets (RFC1918 addresses) as well as public ones.

> **Status:** create, update, delete (including wildcards and A+AAAA) are verified against a live Control D account.
> See [what is verified](docs/reference.md#verification-status).

## Quick start

1. Create a Control D API token with write access (an operator action in the Control D dashboard) and store it:
   `kubectl create secret generic controld --from-literal=api-token=...`
2. List your profile IDs:
   ```bash
   curl -H "Authorization: Bearer $CONTROLD_API_TOKEN" https://api.controld.com/profiles
   ```
3. Deploy ExternalDNS with the webhook sidecar, `--registry=noop` and `--policy=sync`
   ([values file](examples/external-dns-values.yaml)).
4. Annotate a resource ([example](examples/service.yaml)) and wait one sync interval.

Step-by-step: [tutorial](docs/tutorial-first-record.md).

## Documentation

| I want to...                                   | Read                                                      |
| ---------------------------------------------- | --------------------------------------------------------- |
| Get my first record resolving                  | [Tutorial](docs/tutorial-first-record.md)                 |
| Target several profiles, run two instances, debug a missing record | [How-to guides](docs/how-to.md)       |
| Look up env vars, annotations, record mapping, errors | [Reference](docs/reference.md)                     |
| Understand why ownership is a comment, not a folder | [Explanation](docs/explanation-ownership.md)         |
| Copy manifests                                 | [`examples/`](examples/)                                  |

## Requirements

- ExternalDNS with the webhook provider, run with `--registry=noop` (Control D has no TXT rules).
- A Control D API token with write access.
- At least one target profile: the `webhook-controld-profiles` annotation or `CONTROLD_DEFAULT_PROFILES`.

## Image

The release workflow publishes `ghcr.io/j0sh3rs/external-dns-controld-webhook` with tags `X.Y.Z` (no leading `v`),
`X.Y` and `latest`. Nothing is published until the first release PR is merged; the examples reference `0.1.0`, so
adjust it to the first release. Always pin an `X.Y.Z` tag, not `latest`.

## Development

```bash
go build ./... && go vet ./... && go test -race ./...
```

Webhook-facing import boundary (same rule as upstream `scripts/webhook-deps.sh`); the output must be empty:

```bash
go list -deps ./... | grep -E '^(k8s\.io/client-go|k8s\.io/api/|k8s\.io/apimachinery/pkg/apis|sigs\.k8s\.io/controller-runtime|sigs\.k8s\.io/external-dns/(source|pkg/apis|pkg/events))(/|$)'
```

`sigs.k8s.io/external-dns` is pinned to an upstream `master` pseudo-version because in the `v0.24.0` release `plan`
imports `pkg/events` and drags in `client-go`. Move back to a tagged release once one contains the fix.

Live smoke tests (need a real token and a scratch profile; they clean up after themselves):

```bash
CONTROLD_API_TOKEN=... CONTROLD_LIVE_PROFILE=abc1234x go test -tags live -count=1 ./internal/provider
```

### Releases

Commits follow [Conventional Commits](https://www.conventionalcommits.org/). [release-please](https://github.com/googleapis/release-please)
opens a release PR from them; merging it tags the release and builds and pushes the image.

## License

Apache 2.0, see [LICENSE](LICENSE).
