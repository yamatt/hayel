# Hayel 🐪

[![Test](https://github.com/yamatt/hayel/actions/workflows/test.yml/badge.svg?branch=main)](https://github.com/yamatt/hayel/actions/workflows/test.yml)
[![codecov](https://codecov.io/gh/yamatt/hayel/graph/badge.svg)](https://codecov.io/gh/yamatt/hayel)
[![Go Version](https://img.shields.io/github/go-mod/go-version/yamatt/hayel)](https://github.com/yamatt/hayel/blob/main/go.mod)
[![License](https://img.shields.io/github/license/yamatt/hayel)](https://github.com/yamatt/hayel/blob/main/LICENSE)
[![Release](https://img.shields.io/github/v/release/yamatt/hayel)](https://github.com/yamatt/hayel/releases/latest)
[![Docker Image](https://img.shields.io/badge/Docker-ghcr.io%2Fyamatt%2Fhayel-blue?logo=docker)](https://ghcr.io/yamatt/hayel)

Running your own single-user, serverless Git server focused on HTTPS and OIDC authentication.

It authenticates requests with OIDC and invokes Git's built-in `git-http-backend` to manage on-disk repositories over HTTP.

Any user successfully authenticated by the configured OIDC provider is authorized to use the server. Hayel does not maintain a separate local user allowlist. Optionally, `repo_access_claim` restricts *which* repositories an authenticated user may use, based on a claim from their OIDC provider — see [Restricting access to specific repositories](#restricting-access-to-specific-repositories).

Repositories are addressed by paths such as `/group/repo-name`. A bare repository is created automatically when the first push is received at that path. An authenticated `DELETE /group/repo-name` removes the repository and returns `204 No Content`.

An authenticated `GET /` returns JSON containing all repositories, for example `{"repositories":["group/repo-name"]}`.

The current configuration stores sessions in memory, so if the server restarts, it will have to re-verify the user, which can be slow.

## Running the server

Create or mount a directory containing bare repositories, then run:

```text
go run ./cmd/hayel-server
```

### Configuration

The server accepts configuration from a TOML file, `HAYEL_*` environment variables, or command-line flags. Sources are applied in this order, so later sources override earlier ones: defaults, TOML file, environment variables, then flags. Set `HAYEL_CONFIG` or pass `--config` to select a TOML file.

Example `hayel.toml`:

```toml
listen = ":8080"
repository_root = "/repositories"
template_directory = "/opt/hayel/template"
oidc_issuer = "https://issuer.example.com"
oidc_client_id = "hayel"
oidc_client_secret = "change-me"
oidc_redirect_url = "https://git-server.example.com/auth/callback"
```

The corresponding environment variables and command-line flags are:

- `HAYEL_LISTEN` / `--listen` (default `:8080`): Address for the Hayel gateway.
- `HAYEL_REPOSITORY_ROOT` / `--repository-root` (default `/repositories`):
  Directory containing bare Git repositories.
- `HAYEL_TEMPLATE_DIRECTORY` / `--template-directory` (default blank/off):
  Directory containing Git templates copied into each new repository. If unset, hook dispatch is disabled.
- `HAYEL_OIDC_ISSUER` / `--oidc-issuer` (default N/a): OIDC issuer URL.
- `HAYEL_OIDC_CLIENT_ID` / `--oidc-client-id` (default N/a): OIDC client ID.
- `HAYEL_OIDC_CLIENT_SECRET` / `--oidc-client-secret` (default N/a):
  OIDC client secret.
- `HAYEL_OIDC_REDIRECT_URL` / `--oidc-redirect-url` (default N/a):
  Registered callback URL, for example
  `https://git.example.com/auth/callback`.
- `HAYEL_SESSION_TTL` / `--session-ttl` (default `12h`): How long a browser
  login session stays valid, both as the session cookie's lifetime and as
  the server-side expiry checked on every request. Accepts any Go duration
  string, for example `30m` or `24h`.
- `HAYEL_REPO_ACCESS_CLAIM` / `--repo-access-claim` (default blank/off): Name
  of an OIDC claim that lists the repository path patterns a user may
  access. If unset, every authenticated user may access every repository,
  as described above. See [Restricting access to specific repositories](#restricting-access-to-specific-repositories).

### Restricting access to specific repositories

By default any authenticated user can read, push to, and delete any
repository. Setting `repo_access_claim` to the name of an OIDC claim turns
on per-repository authorization: Hayel reads that claim from the user's
verified ID token and only allows access to repositories whose path
matches one of the claim's values.

A claim value can be:

- a single repository path, e.g. `group/repo-name`,
- a glob pattern matched one path segment at a time, e.g. `group/*` (this
  matches `group/repo-name` but not `group/sub/repo-name`),
- several patterns, either as a JSON array (`["group/*", "other/repo"]`) or
  as a comma-separated string (`group/*, other/repo`).

How you get your IdP to emit such a claim is provider-specific. For
example, in [Pocket ID](https://github.com/pocket-id/pocket-id) you can
add a custom claim to a user group (e.g. key `hayel_repos`, value
`["group/*"]`); every member of that group then gets `hayel_repos` on
their token, and Pocket ID automatically unions the values of multiple
groups a user belongs to. Other providers (Keycloak, Auth0, Okta,
Authentik, ...) have their own way of mapping groups or roles onto a
custom token claim — Hayel just reads whatever ends up under the
configured claim name, in whichever of the shapes above it takes.

Access decisions are only as fresh as the token or session they were
read from: a change to a user's groups/claims in the IdP takes effect the
next time they log in (browser sessions) or their client requests a fresh
token (CLI/git pushes), not immediately. A shorter `session_ttl` makes
browser sessions reflect access changes sooner, at the cost of asking
users to log in more often.

### Hook dispatch templates

It is possible to specify programs to run as a git hook on the server based on a repo.

This would be useful if you want to setup a scalable CI pipeline.

```mermaid
sequenceDiagram
    autonumber
    participant User as Git Client
    participant Hayel as Hayel Server
    participant Git as git-http-backend
    participant Repo as Repo Directory
    participant Tpl as Template Repo
    participant Hook as Hooks in Repo Directory
    participant Disp as hayel-hook-dispatch
    participant HookRepo as Local Hook Repo

    User->>Hayel: Push to /group/repo
    Hayel->>Git: Serve git-receive-pack request

    alt Repo does not exist
        Hayel->>Repo: git init --bare --template <template_directory>
        Hayel->>Tpl: Read template directory
        Tpl-->>Repo: Populate hooks/ with symlinks to hayel-hook-dispatch
    end

    User->>Git: Receive pack and update refs
    Git->>Repo: Updates
    Git->>Hook:Runs
    Hook->>Disp: Execute with original hook argv
    Disp->>Disp: Read HAYEL_HOOK_REPO_DIR
    Disp->>Disp: Create temporary directory
    Disp->>HookRepo: Git archive hook repo to
    Repo-->>HookRepo: Archive of repo contents
    Disp->>HookRepo: Find and run hooks/<hook-name> from extracted repo
    HookRepo-->>Disp: Exit code
    Disp-->>Hook: Return exit code
    Hook-->>Git: Hook pass/fail
    Git-->>User: Push accepted or rejected
```

The base hooks come from a template directory that is used when creating a new repo. These base hooks are symlinks to the hook dispatcher.

The dispatcher is provided an environment variable that tells it where the hook source repo is. The hook dispatcher archives that repository and runs the relevant hook program from the extracted snapshot.

That way you can update the hook source repo to change the hooks for all repos.

You need create the repo in Hayel that contains the hooks in the `hooks` directory and using the same name as the hook names.

Once you have pushed that repo to Hayel you need to provide Hook Dispatch the hooks repo directory by setting `HAYEL_HOOK_REPO_DIR`.

If you don't want to use this feature, leave `HAYEL_TEMPLATE_DIRECTORY`.

If you set `HAYEL_HOOK_REPO_DIR` before you have created a hook repo, it will block all future pushes until it is unset.

If `HAYEL_TEMPLATE_DIRECTORY` is unset when repos are pushed to Hayel, they will be missing the hooks and you will have to manually add them.

Note the hooks can access anything on the server. If you use `repo_access_claim` to restrict access, make sure the hook-source repository's path is covered by only the most trusted users' claim values: anyone who can push to it can run arbitrary code as the server on every future push, to every repository.

## Configuring your local Git to authenticate to Hayel

You need to add an OIDC app to your IdP. The app will need Public Clients and PKCE.

You will need the Client ID to configure Git.

Then:

1. [You need git-credentials-oauth installed](https://github.com/hickford/git-credential-oauth).
1. Configure as follows:

```bash
git config --global credential.https://git-server.example.com.oauthClientId "CLIENT_ID"
git config --global credential.https://git-server.example.com.oauthScopes "openid profile email groups"

git config --global credential.https://git-server.example.com.oauthAuthURL "https://idp.exmaple.com/authorize"
git config --global credential.https://git-server.example.com.oauthTokenURL "https://idp.exmaple.com/api/oidc/token"
```

You should also configure Git to cache the tokens from your IdP so you're not opening your browser to authenticate on every push.

```bash
git config --global credential.https://git-server.example.com.helper "cache --timeout 28800" # in seconds (28800 is 8 hours)
git config --global --add credential.https://git-server.example.com.helper oauth
```
