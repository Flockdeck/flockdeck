# Contributor workflow setup

PR review runs in two halves. `pr-review.yml` calls `reusable-pr-diff.yml`,
which uploads the diff with a read-only token. `pr-review-post.yml` then calls
`reusable-pr-review-post.yml`, which reviews the diff and comments. The relay
and remote repos also have `compat-check.yml`, which calls flockdeck-relay's
`reusable-compat-check.yml`.

These pieces are set up by hand in GitHub's settings.

## GitHub App

Register a GitHub App under the Flockdeck org with `Contents: Read` and
`Pull requests: Write`, and install it on the repos that run PR review. Store
its ID and private key as org-level Actions secrets:

- `PR_REVIEW_APP_ID`
- `PR_REVIEW_APP_PRIVATE_KEY`

Without them the post job uses `GITHUB_TOKEN`, which can only comment on PRs
from branches in the same repo.

## LLM API key

Add `PR_REVIEW_LLM_API_KEY`, an API key for the model named by `GEMINI_MODEL`
in `reusable-pr-review-post.yml`. Without it the review step logs a warning
and posts nothing; the PR check stays green.

## Approval gate

In each public repo, create a `pr-review-external` environment (Settings >
Environments) with required reviewers. A maintainer then approves the review
of a PR from anyone without write access. Without the environment, the job
runs without approval.

## Cross-repo workflow access

flockdeck-relay's `reusable-compat-check.yml` is private, so flockdeck-relay's
Settings > Actions > General > Access must allow repositories in the same
organization to use it.

flockdeck-remote's `compat-check.yml` reads flockdeck-relay with the
`FLOCKDECK_RELAY_TOKEN` secret, and flockdeck-relay's CI reads
flockdeck-remote with `FLOCKDECK_REMOTE_TOKEN`. Once the GitHub App is
installed on both repos with `contents: read`, both tokens can be replaced
with App installation tokens.
