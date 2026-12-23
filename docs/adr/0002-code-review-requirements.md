# Code review requirements

Changes reach `main` only through a pull request, and every PR is reviewed. The
rules below are written for the day a second reviewer exists; today the author
merges their own change after reviewing it.

## Who approves

- Default: the author of the PR merges, after they themselves have reviewed the
  diff. This is a review of their own change, recorded in the merge.
- With at least two active developers: an approved review is required for changes
  that are not trivial (typo fixes, reverts, docs), and that review must come from
  someone other than the author.

## What a review establishes

General:

- the change does what it says;
- no obvious mistake or overlooked case;
- clarity where the next reader will need it.

Security-specific, since this webhook holds a Control D API token:

- the token never leaves the process, is never logged, and is never written into
  an error message or a metric label;
- every write to the Control D API goes through the shared client, and the
  ownership comment check runs before any write, so a hand-made rule is never
  overwritten;
- the webhook does not take instructions from the data it reads.

## How heavy the review is

The diff shape decides the attention:

- roughly 100 lines changed, 1 file: skim;
- roughly 400 lines, or touching the client or the provider: full review;
- anything involving the API, the token, a dependency bump or a workflow file:
  full review, plus a rehearsed release plan.

## Requirements for the author

- PR titles follow the [Conventional Commits](https://www.conventionalcommits.org/)
  specification, and the title is clear enough to be a release note;
- the tests that cover the change pass;
- any new behavior is documented in the docs it changes;
- no confidential information in the diff, in the commit message or in the
  history.

## When the review happens

- On every PR, before merge;
- after review, on the merge of the release PR into `main`.

## Considered Options

- **Require a second reviewer before merging.** Rejected for now: it would block
  every change while the project has one human developer. Revisit when that stops
  being true.
- **Require a security review for API changes.** Rejected as a separate step:
  the security requirements above are already part of the review checklist.

## Consequences

A change may be merged with a short review delay if the author is also the
reviewer and the maintainer is unavailable. A change that is broken is caught by
the CI checks (tests, fuzzing, linters, scanners) and by the next reader of the
change; the coverage floor and the quality-checks matrix in CONTRIBUTING.md are
the backstop.