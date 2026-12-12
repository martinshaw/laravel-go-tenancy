# Changelog

## v0.3.0

- Opt-in permission-controlled PostgreSQL: when
  `DatabaseConfig.PermissionControlled` /
  `TENANCY_DATABASE_PERMISSION_CONTROLLED=true`, create/delete pipelines create
  a LOGIN role per tenant database, persist `tenancy_db_username` /
  `tenancy_db_password`, rewrite `tenancy_db_url` for the pool, and drop the
  role on teardown (PostgreSQL 15+ public schema ownership transfer included).
- Opt-in `bootstrappers.RootURL` (not in the default set) stores a tenant root
  URL on context; read it with `tenancy.RootURL(ctx)`.
- `Package.UpdateDomain` renames a domains-table hostname (Herd unlink/link when
  active, resolver cache invalidation) and dispatches `events.DomainUpdated`.
- Opt-in `pkg.ScopeSessions()` middleware binds the HTTP session to the current
  tenant id (`tenancy_tenant_id`); mismatch returns 403. Documented how to omit
  the Session bootstrapper for shared-cookie central auth.
- Docs: multi-database, bootstrappers, events, tenants-and-domains, herd,
  security, configuration.

## v0.2.1

- Highlight homepage code examples with Shiki (`github-dark-dimmed`, same as
  docs) and style injected panels via `:global` so padding, font size, and the
  split layout work with `set:html` snippets.

## v0.2.0

- Add `examples/saas-helpdesk`: practical multi-tenant support-desk demo
  (central marketing/signup vs per-org ticket inbox, HTML UI, cross-org close
  via `pkg.Run`, DB debug dialog, isolation tests).
- Harden every example’s `stop_herd_app_servers` to kill Herd Go upstreams by
  listen port and any process holding `storage/` FDs (avoids stale SQLite
  inodes when aliases use go-build cache binaries).
- Document the Herd multi-process / reset-data caveat in `docs/examples.md`,
  root `AGENTS.md`, and example READMEs.

## v0.1.2

- Add `pkg.OnCentral` to register central routes for every `CentralDomains`
  host; adopt it in all example apps; cover multi-host routing in tests.
- Ship an Astro GitHub Pages marketing site (`pages/`) generated from `docs/`,
  with deploy-on-release workflow, docs syntax highlighting, and refreshed
  branding aligned with Laravel Go.
- Prefer “Laravel Go” naming in docs and READMEs; keep docs/README/Pages sync
  guidance in agent rules.

## v0.1.1

- Fix Herd alias detection when Herd’s app server omits its bin from `PATH`
  (resolve CLI from default install locations; prepend bin so the shim finds
  `php`; ignore false-positive `herd which` output).
- Add `pkg.EnsureHerdAlias` for linking/rewriting local tenant hosts.
- Add identification example apps (`path`, `subdomain`, `domain-or-subdomain`,
  `request-data`, `origin`) with tests; expand `basic`; run all `examples/*/`
  in CI.
- Point the basic example at apex `laravel-go-tenancy-example-basic.com` and
  stop all per-alias Herd Go processes from example scripts.

## v0.1.0

First public release of `github.com/martinshaw/laravel-go-tenancy`.

- Context-scoped multi-tenancy for Laravel Go
- Multi-database (default) with pooled connections; single-database opt-in
- Identification middleware, early/universal routes, bootstrappers
- Lifecycle commands, Herd local domain aliases, docs + basic example
