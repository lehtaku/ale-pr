# ale-pr

A command-line tool for routine code-review work on pull requests across Git hosting platforms: list and inspect pull requests, post review comments, and clear a "changes requested" status once comments are handled. It's meant for the terminal, cron jobs and AI assistants alike: every command has `--json` output and stable exit codes, and every write command has `--dry-run`.

Supported platforms: Bitbucket Cloud and GitHub.

**Status:** early development. Working so far: `auth set`, `auth test`, `pr show`, `pr list`, `pr approve`, `pr comment`, `pr reviewers` and `pr unblock`. The full interface is in [docs/spec.md](docs/spec.md).

## Install

Requires Go 1.27 or later.

```sh
go install github.com/lehtaku/ale-pr/cmd/ale-pr@latest
```

From a clone of this repository:

```sh
go install ./cmd/ale-pr
```

`go install` puts the binary in `$(go env GOPATH)/bin` (usually `~/go/bin`), or in `$GOBIN` when it's set; that directory must be on your `PATH`. Check the installation with:

```sh
ale-pr --version
```

## Quick start

1. [Create an API token](#tokens) for each platform you use.
2. [Write the config file](#configuration) with one profile per account.
3. Store the tokens in the macOS Keychain: `ale-pr auth set <profile>`.
4. Check that they work: `ale-pr auth test`.
5. Inside a clone of a repository: `ale-pr pr show <id>`.

## Tokens

ale-pr needs one token per platform account. Tokens expire on the date you pick when creating them; `ale-pr auth test` reports an expired token as `auth_invalid`.

### Bitbucket Cloud

Create an API token with scopes at [Atlassian account → Security → API tokens](https://id.atlassian.com/manage-profile/security/api-tokens): choose **Create API token with scopes**, then the **Bitbucket** app. Bitbucket app passwords no longer work.

| Scope | Used by |
|---|---|
| `read:user:bitbucket` | `auth test`, and `@me` in later commands |
| `read:pullrequest:bitbucket` | `pr show`, `pr list`, `pr comment` (Bitbucket lists posting comments under the read scope) |
| `write:pullrequest:bitbucket` | `pr approve`, `pr reviewers` (changing reviewers), `pr unblock` (removing your change request) |
| `read:repository:bitbucket` | `pr list --all-repos` (listing a workspace's repositories); the diff-line check of `pr comment` (Bitbucket redirects a pull request's diff to the repository diff) |

The scopes per endpoint come from Bitbucket's OpenAPI description. The commands that work today need all four.

### GitHub

Create a [fine-grained personal access token](https://github.com/settings/personal-access-tokens/new) with access to the repositories you review, and these repository permissions:

| Permission | Used by |
|---|---|
| Metadata: read (added automatically) | every command |
| Pull requests: read and write | `pr show`, `pr list`, `pr approve`, `pr comment`, `pr reviewers`, `pr unblock` (write is needed for approving, commenting, requesting reviews and dismissing your review) |

`auth test` works with any valid token. No Issues permission is needed: `pr show` reads conversation comments with the Pull requests permission.

A fine-grained token covers the repositories of one owner. For repositories of several owners, use one profile per owner, or a classic token with the `repo` scope.

## Configuration

ale-pr reads `~/.config/ale-pr/config.toml` (or `$XDG_CONFIG_HOME/ale-pr/config.toml`). Each profile ties a set of repositories to a platform and a token:

```toml
[profiles.work]
provider = "bitbucket-cloud"
match    = ["bitbucket.org/<workspace>/*"]
token    = "keychain:ale-pr/work"

[profiles.personal]
provider = "github"
match    = ["github.com/<owner>/*"]
token    = "env:GITHUB_TOKEN"
```

| Key | Required | Meaning |
|---|---|---|
| `provider` | yes | `bitbucket-cloud` or `github` |
| `match` | yes | `host/owner/repo` patterns of the repositories this profile covers; `*` matches within one path segment |
| `token` | yes | where the token is: `keychain:<service>/<account>` or `env:<NAME>` |
| `base_url` | no | API root; leave it out for bitbucket.org and github.com. For GitHub Enterprise Server, e.g. `https://github.example.com/api/v3` |

- Profile names may contain letters, digits, `-` and `_`. Unknown keys are errors, so typos don't pass silently.
- ale-pr picks the profile whose `match` patterns cover the repository (`--repo`, or the `origin` remote of the current directory), or the one named with `--profile`. No match, or more than one, is an error.
- Patterns match the host as written in the remote, except that `ssh.bitbucket.org` counts as `bitbucket.org`. If you use an SSH host alias (`git@bitbucket-work:<workspace>/<repo>.git`), add a pattern with that alias, e.g. `bitbucket-work/<workspace>/*`, or pass `--repo`.
- Tokens are never stored in the file: `keychain:<service>/<account>` reads the macOS Keychain, and `env:<NAME>` reads an environment variable.
- Bitbucket has no workspace-wide "pull requests I'm reviewing" query, so `pr list --all-repos` checks each repository a pattern covers. Prefer narrow patterns, such as `bitbucket.org/<workspace>/<repo>` or `bitbucket.org/<workspace>/team-*`.

The full reference is in [docs/spec.md](docs/spec.md) §7–8.

## Commands

### Global flags

| Flag | Meaning |
|---|---|
| `--json` | machine-readable output (see [Output and exit codes](#output-and-exit-codes)) |
| `--profile <name>` | use this profile instead of matching the repository |
| `--repo <host>/<owner>/<repo>` | act on this repository instead of the current directory's `origin` remote |
| `-h`, `--help` | help for any command |
| `--version` | print the version |

### `ale-pr auth set <profile>`

Stores a profile's token in the Keychain item its `token` reference names.

```sh
ale-pr auth set work              # prompts for the token without echoing it
pbpaste | ale-pr auth set work    # or pipe it in
```

```
Stored the token of profile "work" in keychain:ale-pr/work.
```

The token is never passed as a process argument or printed. Running it again replaces the stored token. Profiles whose token comes from `env:<NAME>` can't be set this way; set the variable instead. To check that an item exists without showing the token:

```sh
security find-generic-password -s ale-pr -a work
```

### `ale-pr auth test`

Asks each platform who the token belongs to, for every profile or only `--profile`. Exits with 0 when every check passes.

```
PROFILE   PROVIDER         RESULT
personal  github           ok: Your Name (your-login)
work      bitbucket-cloud  ok: Your Name (your-nickname)
```

A failed check shows `failed: <reason>` and sets the exit code of the first failure.

### `ale-pr pr show <id>`

Shows a pull request: title, URL, state, author, branches, reviewers and their status, the description, and every comment thread with its location and resolved state.

```sh
ale-pr pr show 42                                   # inside a clone of the repository
ale-pr pr show 42 --repo bitbucket.org/<workspace>/<repo>
ale-pr pr show 42 --repo github.com/<owner>/<repo>
ale-pr pr show 42 --json
```

```
Add parser
https://bitbucket.org/<workspace>/<repo>/pull-requests/42

State:      open
Author:     Author Person
Branches:   feature/parser -> main
Reviewers:  Ann (approved), Bob

Adds the parser.

src/a.go:10-12 (new side), unresolved
  Ann, 2026-10-31T10:00:00Z:
    Rename this.
  Author Person, 2026-10-31T10:02:00Z:
    Done.
```

- Times are UTC. "new side" is the pull request's version of the file, "old side" the target branch's.
- Deleted comments and your unpublished draft comments aren't shown.
- On Bitbucket, `head_commit` is an abbreviated hash and `outdated` is always `null`.
- On GitHub, people are shown by login. Conversation comments and review summaries are general threads that can't be resolved (`resolved` is `null`), and an outdated review thread may have no current `line`. Deleted accounts appear as `ghost`.

### `ale-pr pr list`

Lists open pull requests in the repository, or with `--all-repos` in every repository your profiles cover, most recently updated first.

```sh
ale-pr pr list                        # inside a clone of the repository
ale-pr pr list --reviewer @me         # only the ones you're reviewing
ale-pr pr list --all-repos --reviewer @me                # your review queue across all profiles
ale-pr pr list --all-repos --reviewer @me --unapproved   # ...without the ones you've already approved
ale-pr pr list --all-repos --profile work --limit 10 --json
```

```
REPO                       ID  TITLE               AUTHOR       UPDATED
bitbucket.org/<ws>/<repo>  43  [draft] Draft idea  Some Person  2026-11-01T10:00:00Z
bitbucket.org/<ws>/<repo>  42  Add parser          Your Name    2026-10-31T09:15:00Z
```

| Flag | Meaning |
|---|---|
| `--reviewer <user>` | only pull requests this user is reviewing: `@me`, a GitHub login, or a Bitbucket account UUID (`{…}`, shown as `id` by `ale-pr auth test --json`) |
| `--unapproved` | with `--reviewer`, leave out pull requests the user has approved |
| `--limit <n>` | at most n pull requests (default 50) |
| `--all-repos` | every repository the `match` patterns cover, for all profiles or only `--profile`; can't be combined with `--repo` |

- On GitHub, `--reviewer` matches pull requests where the user is requested (directly or through a team) or has already submitted a review. New pull requests can take a few seconds to show up in GitHub's search.
- On Bitbucket, `--reviewer` matches only pull requests where the user is a requested reviewer. Bitbucket can't search by participant, so a pull request you approved or commented on without being added as a reviewer isn't listed.
- `--unapproved` keeps pull requests where you requested changes or haven't reviewed yet. On GitHub, your latest approving, changes-requested or dismissed review counts, so a dismissed approval is listed again.
- `--all-repos` on GitHub runs one search per `match` pattern. On Bitbucket it lists the workspace's repositories and queries each matching one, 8 at a time: a pattern such as `bitbucket.org/<workspace>/*` costs one request per repository in the workspace, so narrow patterns are faster. Patterns with a wildcard in the owner (`github.com/*/repo`) can't be listed.
- If some repositories or profiles fail, the others are still listed. Each failure is printed to stderr as `ale-pr: <repository or profile>: <message>` (or listed in `errors` with `--json`), and the exit code is that of the first failure.

### `ale-pr pr approve <id>`

Approves a pull request as you. If you had requested changes, the approval replaces your change request.

```sh
ale-pr pr approve 42                 # inside a clone of the repository
ale-pr pr approve 42 --dry-run       # show the requests without sending them
ale-pr pr approve 42 --repo github.com/<owner>/<repo> --json
```

```
Approved bitbucket.org/<ws>/<repo>#42.
```

| Flag | Meaning |
|---|---|
| `--dry-run` | do the reads and checks, print the HTTP requests that would be sent, and send nothing |

- If you've already approved the pull request, nothing is sent and the command still succeeds (`already_approved` with `--json`).
- On Bitbucket, a change request of yours is removed first, then the pull request is approved. On GitHub, the approving review is tied to the head commit ale-pr read, so a commit pushed in the meantime isn't approved unseen.
- Merged and closed pull requests are refused (exit 2). GitHub doesn't let you approve your own pull request; that error comes from GitHub.

### `ale-pr pr comment <id>`

Posts a comment on a pull request: a general comment, a comment on lines of the diff, or a reply.

```sh
ale-pr pr comment 42 --body "Looks good overall."
ale-pr pr comment 42 --file src/app.go --line 120 --body "Off by one?"
ale-pr pr comment 42 --file src/app.go --start-line 118 --line 120 --body-file review.md
ale-pr pr comment 42 --file src/old.go --line 7 --side old --body "Why removed?"
ale-pr pr comment 42 --reply-to 1234567 --body-file - --dry-run < reply.md
```

```
Posted comment 1234568: https://github.com/<owner>/<repo>/pull/42#discussion_r1234568
```

| Flag | Meaning |
|---|---|
| `--body <text>` | the comment text, in Markdown |
| `--body-file <path>` | read the text from a file; `-` reads stdin. Give exactly one of `--body` and `--body-file` |
| `--file <path>` | comment on lines of this file in the diff; needs `--line` |
| `--line <n>` | the line to comment on, or the last line of a range |
| `--start-line <n>` | the first line of a multi-line range ending at `--line` |
| `--side new\|old` | the version `--line` refers to: `new` (default) is the pull request's source, `old` its target |
| `--reply-to <comment-id>` | reply in the thread of this comment (IDs as `pr show --json` gives them); can't be combined with `--file` |
| `--dry-run` | do the reads and checks, print the HTTP request that would be sent, and send nothing |

- Before posting a comment on lines, ale-pr checks them against the pull request's diff: the file must be in the diff, and the whole range must lie inside one hunk on the chosen side (added, removed or context lines). Otherwise nothing is posted and the command exits 5; with `--json`, the error's `details.commentable_ranges` lists the ranges that can be commented on.
- On GitHub, a comment on lines is tied to the head commit ale-pr read, and only inline comments can be replied to; a reply to a conversation comment is refused (exit 4).
- `--json` prints the created comment, or with `--dry-run` the request that would be sent (`{"dry_run": true, "requests": [...]}`).

### `ale-pr pr reviewers <id>`

Lists a pull request's reviewers, or requests or withdraws reviews.

```sh
ale-pr pr reviewers 42                                   # list reviewers and their status
ale-pr pr reviewers 42 --add <account-id> --dry-run      # show the request without sending it
ale-pr pr reviewers 42 --add <login>,<login> --remove <login> --repo github.com/<owner>/<repo>
```

```
NAME      STATUS
Some One  approved
Updated the reviewers of bitbucket.org/<ws>/<repo>#42: added Other Person.
```

| Flag | Meaning |
|---|---|
| `--add <user>` | request a review from this user; repeat or separate with commas |
| `--remove <user>` | withdraw this user's review request; repeat or separate with commas |
| `--dry-run` | do the reads and checks, print the HTTP requests that would be sent, and send nothing; needs `--add` or `--remove` |

- A user is `@me`; on Bitbucket an account UUID (`{…}`) or an Atlassian account ID (the ID Jira uses too); on GitHub a login. Names aren't looked up: Bitbucket display names can be nicknames, so look the person up elsewhere, for example in Jira, and pass the ID.
- Every user is looked up first. An unknown user is refused (exit 4), and so is adding the pull request's author (exit 2); nothing is sent.
- Users already requested aren't added again, and users who aren't requested aren't removed. When nothing changes, nothing is sent and the command still succeeds (`unchanged` with `--json`).
- On Bitbucket, the whole new reviewer list is sent in one request, so a reviewer change someone makes between ale-pr's read and write is overwritten. On GitHub, a review request ends when the reviewer submits a review: `--add` then asks them for a new review, and `--remove` doesn't touch reviews already submitted.
- Listing works on any pull request; changing reviewers only on open ones (exit 2 otherwise). GitHub's own refusals, such as a reviewer who isn't a collaborator, come back as API errors (exit 7).

### `ale-pr pr unblock <id>`

Clears your "changes requested" status once both of these hold:

1. Every thread you started that can be resolved is resolved.
2. The author has pushed since your latest change request.

```sh
ale-pr pr unblock 42                 # inside a clone of the repository
ale-pr pr unblock 42 --dry-run       # check the conditions and show the request without sending it
ale-pr pr unblock 42 --repo github.com/<owner>/<repo> --json
```

```
Not unblocking bitbucket.org/<ws>/<repo>#42; nothing sent:
  unresolved threads you started: 920058164, 920058194
  no commits pushed since your change request (2026-12-16T10:14:56Z)
```

| Flag | Meaning |
|---|---|
| `--dry-run` | do the reads and checks, print the HTTP request that would be sent, and send nothing |

- On Bitbucket, your change request is removed. On GitHub, your changes-requested review is dismissed with a message on the pull request: "Unblocked by ale-pr: my review threads are resolved and new commits were pushed". Dismissing can be restricted on protected branches; a refusal exits 3.
- Threads that can be resolved: every thread on Bitbucket, general comments included; on GitHub only review threads (comments on lines), not conversation comments.
- New commits: the pull request's head commit differs from the one at your change request, so a force push counts too.
- If you haven't requested changes, or the conditions don't hold, nothing is sent and the command still succeeds (`not_blocked` or `conditions_not_met` with `--json`). Merged and closed pull requests are refused (exit 2).

## Output and exit codes

- stdout carries only the result; errors go to stderr as one line, `ale-pr: <message>`.
- With `--json`, stdout carries exactly one JSON document, and an error is one JSON object on stderr: `{"error": {"code": "...", "message": "...", "details": {}}}`. The JSON fields are a stable contract ([docs/spec.md](docs/spec.md) §4); the text output may change.

| Exit | Meaning | Error codes |
|---|---|---|
| 0 | success | |
| 1 | unexpected internal error | `internal` |
| 2 | bad input: flags, arguments, config, profile or repository | `usage`, `config_not_found`, `config_invalid`, `profile_not_found`, `profile_ambiguous`, `repo_not_detected` |
| 3 | authentication or permission | `auth_missing`, `auth_invalid`, `permission_denied` |
| 4 | not found | `not_found` |
| 5 | inline comment target not in the diff | `line_not_in_diff`, `file_not_in_diff` |
| 6 | not supported by the platform | `unsupported` |
| 7 | API or network failure | `api_error`, `network_error`, `rate_limited` |

## Troubleshooting

| Message | Fix |
|---|---|
| `config file not found: …` | create `~/.config/ale-pr/config.toml` ([Configuration](#configuration)) |
| `no token in the Keychain for keychain:…` | run `ale-pr auth set <profile>` |
| `environment variable … is not set or empty` | export the variable the `env:` reference names |
| `… HTTP 401 …` (`auth_invalid`) | the token is wrong or expired; create a new one and run `ale-pr auth set` again |
| `… HTTP 403 …` (`permission_denied`) | the token lacks a scope or permission ([Tokens](#tokens)) |
| `no profile matches …` | add a `match` pattern for the repository, or pass `--profile` |
| `can't read the origin remote …` | run ale-pr inside a git repository, or pass `--repo host/owner/repo` |

## Shell completion

`ale-pr completion <shell>` prints a completion script for `bash`, `zsh`, `fish` or `powershell`. For zsh, add this to `~/.zshrc`:

```sh
source <(ale-pr completion zsh)
```

## Development

```sh
go build ./...
go test ./...
go vet ./...
golangci-lint run
```

## License

MIT; see [LICENSE](LICENSE).
