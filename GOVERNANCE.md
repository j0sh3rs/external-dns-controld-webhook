# Governance

## Model

This project uses a maintainer-heavy governance model. The maintainer
([@j0sh3rs](https://github.com/j0sh3rs)) sets the direction, reviews and merges
contributions, and decides each release. Anyone may propose changes; the
maintainer has final say.

The model is a practical one: the project is maintained by a small team, with
automated tooling (Renovate, release-please) handling dependency and version
updates.

## Roles

| Role | Who | Access |
| ---- | --- | ------ |
| Maintainer | [@j0sh3rs](https://github.com/j0sh3rs) | Merge to `main`, publish releases, close issues, change CI and release configuration |
| Contributors | Anyone | Open issues, open pull requests against `main` |

Decision or change authority follows the role in the table. The maintainer may
delegate substantive decisions, including gated changes, to anyone for a fixed
scope; the scope and duration are written in the discussion and must be
explicit.

## Where decisions are made

All substantive decisions, including bug triage, feature acceptance, breaking
changes, security response and releases, happen in one of these places:

| Place | For |
| ----- | --- |
| Pull request | Code, PR title (which sets the version bump), and review content |
| Issue | Bug reports, proposals and feature requests |
| Commit history | Context for changes (history, authorship, blame) |

External announcements and policy are outside the repo.

## How to become a contributor

Open an issue or a pull request. Contributors should read
[CONTRIBUTING.md](CONTRIBUTING.md) and the
[Code of Conduct](CODE_OF_CONDUCT.md). Review requirements are in
[the ADR](docs/adr/0002-code-review-requirements.md).

## Code of Conduct

The project follows the [Contributor Covenant](CODE_OF_CONDUCT.md). Enforcement
is up to the maintainer, who may remove any commit or access at any time.

## Releasing

Releases are automated by [release-please](https://github.com/googleapis/release-please):
merged PR titles set the version bump, and merging the release PR creates the
tag and publishes the image. See [CONTRIBUTING.md](CONTRIBUTING.md#releases).