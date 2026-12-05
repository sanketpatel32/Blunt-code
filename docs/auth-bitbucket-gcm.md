# Bitbucket Git Credential Manager REST capability

Status: **not confirmed; Bitbucket GCM is intentionally outside the default credential chain**.

This note is the P2 evidence handoff for the roadmap requirement to verify whether the
credential returned by `git credential fill` for `bitbucket.org` can also satisfy Blunt Code's
Bitbucket REST reads. It is not a user credential-storage document and must never contain a real
token, response body, or vault contents.

## Official capability evidence

- Git Credential Manager's Bitbucket development documentation says Bitbucket OAuth can be used
  for both REST API access and Git interactions. It also describes refresh-token behavior for
  Bitbucket OAuth credentials: <https://github.com/git-ecosystem/git-credential-manager/blob/main/docs/bitbucket-development.md>
- GCM configuration documents two Bitbucket authentication modes, `oauth` and `basic`, through
  `credential.bitbucketAuthModes` / `GCM_BITBUCKET_AUTHMODES`: <https://github.com/git-ecosystem/git-credential-manager/blob/main/docs/configuration.md>
- Atlassian documents that OAuth access tokens can authenticate to Bitbucket Cloud REST APIs:
  <https://support.atlassian.com/bitbucket-cloud/docs/use-oauth-on-bitbucket-cloud/>
- Atlassian documents scoped user API tokens for API and Git use, including static Git usernames
  such as `x-bitbucket-api-token-auth` and `x-token-auth`, and says cloning requires
  `read:repository:bitbucket`: <https://support.atlassian.com/bitbucket-cloud/docs/using-api-tokens/>
- Atlassian's API-token permission documentation explicitly says `read:repository:bitbucket`
  does **not** grant access to a repository's pull requests: <https://support.atlassian.com/bitbucket-cloud/docs/api-token-permissions/>

## Why the evidence is insufficient

The documentation proves that Bitbucket OAuth tokens can work on REST in general. It does not
prove the exact credential shape GCM will return on a given machine is sufficient for Blunt Code:

1. GCM may be configured for OAuth mode, Basic/API-token mode, or both.
2. `git credential fill` returns only `username` and `password`; it does not identify whether the
   password is an OAuth access token or a user API token.
3. Blunt Code needs both repository reads and pull-request reads. A token with only
   `read:repository:bitbucket` can pass a repository probe and still fail pull-request APIs.
4. The REST contract for a Bitbucket user API token is Basic `email:<token>`. GCM may return a
   Bitbucket username rather than the Atlassian account email, so even a valid Git credential may
   not provide enough information to construct Blunt Code's REST credential.

Because the returned credential kind and REST scopes are ambiguous, the safe documented fallback is
active: the Bitbucket GCM row is skipped in the default chain. The fake acceptance tests pin that
fallback and verify that no Bitbucket GCM helper invocation occurs.

## Live validation procedure for the repository owner

Use a dedicated disposable private repository and pull request. Do not use a production repository.
Do not paste helper output into chat, logs, screenshots, shell history, or a file. The probe should
print only endpoint names and HTTP statuses.

1. Create a private test repository under a test workspace, commit one file, and open one pull
   request. Note only the workspace slug, repository slug, and PR number.
2. Ensure Git Credential Manager is already configured the way the target user normally configures
   it. Do not install GCM and do not edit `credential.bitbucketAuthModes` for this test.
3. In a short-lived shell, invoke:

   ```text
   protocol=https
   host=bitbucket.org

   ```

   through `git credential fill`, with `GIT_TERMINAL_PROMPT=0` and `GCM_INTERACTIVE=never`. Capture
   stdout in memory only. If the helper prompts or blocks, stop: noninteractive use is not proven.
4. Parse `username` and `password` in memory. Never print either value. Overwrite the local variables
   or close the shell when finished.
5. Treat the password as a possible OAuth/access token and request, using `Authorization: Bearer`:

   - `GET https://api.bitbucket.org/2.0/repositories/{workspace}/{repo}`
   - `GET https://api.bitbucket.org/2.0/repositories/{workspace}/{repo}/pullrequests?state=OPEN&pagelen=1`

   Record only status codes and whether the repository response's `full_name` matches the requested
   repository. Discard response bodies without copying token-bearing or user data.
6. If Bearer does not return 200 for both endpoints, treat the password as a possible user API token.
   Test Basic authentication using the exact account email only if it is already known to the tester
   or the returned username is an email address. Repeat the same two endpoints. Do not infer success
   from Git clone/fetch behavior alone.
7. Test the specific PR endpoint used by the forge client as well:

   - `GET https://api.bitbucket.org/2.0/repositories/{workspace}/{repo}/pullrequests/{id}`

   Repository access and pull-request-list access alone are not enough if this endpoint fails.
8. Revoke/delete the test credential or OAuth grant after the test and delete the disposable
   repository.

## Decision matrix

- **Enable Bitbucket GCM only if** one unambiguous credential shape returns 200 for the repository,
  pull-request list, and pull-request detail endpoints, and Blunt Code can construct that exact REST
  shape from the credential-fill result without extra secrets. For Basic user API tokens, that means
  the result must also supply the account email in a usable form.
- **Keep the current fallback** if the mode is ambiguous, only Git operations succeed, only the
  repository endpoint succeeds, the username is not usable as the REST Basic identity, either PR
  endpoint returns 401/403, or the helper cannot operate noninteractively.
- Any future enabling change must add fake coverage for both the enabled path and failure redaction,
  update the chain table in user documentation, and repeat validation on Windows with the user's
  normal git configuration.
