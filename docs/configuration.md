# Configuration

Decide isolation mode, identification, and local tooling first, then apply
settings in two layers:

1. **Environment** (`TENANCY_*` in `.env` / process env) for deploy-time knobs
   you want ops to change without a rebuild.
2. **Code** in `tenancy.New(func(cfg *tenancy.Config) { … })` for drivers,
   migrations, pipelines, and anything that must be type-safe.

`Register` loads defaults, applies env, then runs your code hooks. Code wins
when both set the same field, so leave a field alone in code when you want the
env value to stick.

## Checklist

| Goal | What to set |
| --- | --- |
| Multi-database (default) | `Config.Drivers` (same slice as `Options.Drivers`), optional `TENANCY_DATABASE_*` |
| Single-database | `TENANCY_SINGLE_DATABASE=true` or `cfg.SingleDatabase = true` |
| Central hostnames | `TENANCY_CENTRAL_DOMAINS` or `cfg.CentralDomains` (exact hosts only) |
| How requests find tenants | Identification env keys below, or `cfg.Identification.*` |
| Tenant schema / seed | `cfg.TenantMigrations`, `cfg.TenantSeed` |
| Local Herd aliases | `TENANCY_HERD_*` or `cfg.Herd`; see [Herd](herd.md) |

## Environment

| Variable | Purpose |
| --- | --- |
| `TENANCY_CENTRAL_DOMAINS` | Comma-separated <abbr title="hostnames that belong to the shared application, never to a tenant">central</abbr> hostnames |
| `TENANCY_DATABASE_TEMPLATE_URL` | Tenant URL template; use `{database}` |
| `TENANCY_DATABASE_NAME_PREFIX` | Prefix for generated DB names (default `tenant`) |
| `TENANCY_DATABASE_MAX_CONNECTIONS` | Pool size per tenant (default `5`) |
| `TENANCY_DATABASE_PERMISSION_CONTROLLED` | Per-tenant PostgreSQL LOGIN roles (default `false`) |
| `TENANCY_MIGRATE_CONCURRENCY` | Parallelism for tenant migrate commands (default `4`) |
| `TENANCY_SINGLE_DATABASE` | Enable single-DB mode |
| `TENANCY_HEADER` | Request-data header (default `X-Tenant`) |
| `TENANCY_QUERY_PARAMETER` | Query key (default `tenant`) |
| `TENANCY_COOKIE` | Cookie name (default `tenant`) |
| `TENANCY_PATH_PARAMETER` | Path parameter (default `tenant`) |
| `TENANCY_TENANT_COLUMN` | Lookup column for path/request data (default `id`) |
| `TENANCY_RESOLVER_CACHE` | Cache successful resolves |
| `TENANCY_SINGLE_DOMAIN_TENANTS` | Store domain on `tenants.domain` |
| `TENANCY_EARLY_IDENTIFICATION` | Register early identify on Web/API stacks |
| `TENANCY_EARLY_STRATEGY` | Early/universal strategy (`domain`, `subdomain`, `domain_or_subdomain`, `path`, `request_data`, `origin`) |
| `TENANCY_DEFAULT_ROUTE_MODE` | Unmarked route mode (`tenant`, `central`, `universal`) |
| `TENANCY_HERD_ALIASES` | Automatic Laravel Herd domain rewrite/aliases (default `true`; effective when Herd is detected) |
| `TENANCY_HERD_BINARY` | Herd CLI name or path (default `herd`) |
| `TENANCY_HERD_TLD` | Local TLD appended to tenant hosts (default `test`) |
| `TENANCY_HERD_ENVIRONMENTS` | Comma-separated `APP_ENV` values where Herd aliases run (default `local` only) |

## Important fields

| Field | Notes |
| --- | --- |
| `Drivers` | Required for multi-database mode |
| `Database.PermissionControlled` | Opt-in PostgreSQL per-tenant roles (default `false`) |
| `TenantMigrations` | Migrations applied to each tenant database |
| `TenantSeed` | Optional function for `tenants:seed` |
| `Bootstrappers` | Override the default set; see [Bootstrappers](bootstrappers.md) (add `RootURL` explicitly when needed) |
| `CreatePipeline` / `DeletePipeline` | Replace default provision/teardown jobs; see [Events and pipelines](events.md) |
| `AutoProvision` / `AutoTeardown` | Default `true` |
| `Identification.EarlyIdentification` | Opt-in early ID (default `false`) |
| `Identification.EarlyStrategy` | How early/universal resolve (default `domain`) |
| `Identification.DefaultRouteMode` | Unmarked routes (default `tenant`, <abbr title="deny the request when a tenant cannot be identified; never silently fall through to the central app">fail-closed</abbr>) |
| `Herd` | Local Laravel Herd aliases; see [Herd](herd.md) |
