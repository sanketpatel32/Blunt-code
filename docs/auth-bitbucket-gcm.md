# Bitbucket Git Credential Manager REST capability

Status: **confirmed for the recorded public fixture; enabled only through repo-aware validation**.

This note records the P2 evidence for using a Bitbucket credential returned by Git Credential
Manager (GCM) without copying or persisting it. It must never contain a real token, response body,
account value, or vault contents.

## Recorded live evidence

Environment: Windows, Git Credential Manager 2.7.3, using the user's normal git configuration.

A targeted noninteractive `git credential fill` request for `protocol=https` and
`host=bitbucket.org` succeeded. The returned password was kept in memory and tested as an
`Authorization: Bearer` credential against the public `atlassian/aui` fixture:

| Probe | Result |
| :--- | :--- |
| Repository read | HTTP 200 |
| Open pull-request list | HTTP 200 |
| Existing pull-request detail | HTTP 200 |
| `/2.0/user` | HTTP 200 |
| Deliberate invalid Bearer control for the same repository, PR list, and PR detail | HTTP 401 each |

No credential value, response body, or account value was emitted or retained by the probe.

Scope boundary: the fixture is public. This evidence proves the current GCM REST OAuth path and the
negative control, but it does **not** prove private-repository or private-workspace scope. Blunt
Code therefore does not globally trust Bitbucket GCM; it validates each candidate against the
caller's linked repository before use.

## Why validation must disambiguate the credential

GCM 2.7.3's `BitbucketHostProvider` stores OAuth access tokens and literal username/password
credentials under the same service shape. Its OAuth flow returns an ordinary username plus an
OAuth access token, while Basic mode can return a username plus an API token. `git credential fill`
returns only `username` and `password`; it does not label which kind it returned.

Blunt Code therefore does not infer the REST shape from the OAuth username and does not require the
optional identity capability. Resolution tries only documented shapes, in this order:

1. **Bearer access token:** the helper password is the token. REST uses `Authorization: Bearer`;
   the git wire form uses the static `x-token-auth` username.
2. **Bitbucket user API token:** possible only when the helper username is an actual email address.
   REST uses Basic `email:token`; the git wire form uses the static
   `x-bitbucket-api-token-auth` username.

A candidate is selected only after read-only validation against the caller's linked repository:
first the repository endpoint, then one bounded open-pull-request page (`pagelen=1`). No identity
endpoint is queried and identity is not required. If the helper output is malformed, the username
is too ambiguous for Basic and Bearer fails, or either validation read fails, the candidate is
skipped with redacted diagnostics and the chain falls through to anonymous.

## Chain and safety contract

- Bitbucket order remains environment, encrypted vault, GCM, anonymous. GitHub's existing env,
  vault, `gh`, GCM, anonymous chain is unchanged.
- Environment and vault hits win before the helper is invoked.
- The helper runs as `git credential fill` with the query on stdin, the user's normal git config,
  `GIT_TERMINAL_PROMPT=0`, `GCM_INTERACTIVE=never`, a timeout, and bounded output.
- GCM credentials are held in memory only. Blunt Code does not copy them into its vault, write them
  to git config, place them in argv or URLs, or persist them in diagnostics.
- Validation is read-only and bounded. It proves repository and pull-request read access for the
  linked repository; Blunt Code's validation requests do not mutate the repository, PR, helper
  store, or git configuration. Any credential refresh inside GCM remains owned by GCM.
- `auth status` has no linked repository, so it does not claim an unvalidated Bitbucket GCM
  credential. It reports the repo-unaware fallback honestly instead.

## References

- GCM 2.7.3 `BitbucketHostProvider` source, including the shared OAuth/Basic storage shape:
  <https://raw.githubusercontent.com/git-ecosystem/git-credential-manager/v2.7.3/src/shared/Atlassian.Bitbucket/BitbucketHostProvider.cs>
- GCM Bitbucket authentication mode documentation:
  <https://github.com/git-ecosystem/git-credential-manager/blob/main/docs/bitbucket-development.md>
- Bitbucket Cloud REST authentication, access-token Bearer use, and `x-token-auth` cloning form:
  <https://developer.atlassian.com/cloud/bitbucket/rest/intro/>
- Bitbucket user API tokens and static git usernames:
  <https://support.atlassian.com/bitbucket-cloud/docs/using-api-tokens/>

## Remaining evidence limits

The live fixture does not establish private scope, every possible OAuth consent scope, or every
GCM configuration. Those cases are intentionally handled by the per-repository validation and
anonymous fallback rather than by a global assumption. Future expansion beyond this behavior needs
new live evidence and fake acceptance coverage first.
