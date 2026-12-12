# Bootstrappers

Bootstrappers are the package’s pluggable runtime features: each one switches a
Laravel concern into a tenant-scoped mode when tenancy starts, then undoes that
switch when tenancy ends. You can keep the defaults, drop some, or add your own
types that implement the same interface.

They run in order on `Initialize` / `Run`, and revert in reverse order on
`End`. State stays on the returned `context.Context` (never in package globals),
so concurrent requests remain isolated.

## Default set

| Bootstrapper | What it turns on for the tenant |
| --- | --- |
| `bootstrappers.Database` | Opens (or reuses) a pooled `*db.DB` for the tenant and binds it as the default connection on context. Preserves the previous connection so `tenancy.Central(ctx)` still reaches the <abbr title="shared application database that stores tenants, domains, and other non-tenant rows">central</abbr> database. Omitted automatically when `SingleDatabase` is true. |
| `bootstrappers.Cache` | Puts a tenant-prefixed `*cache.Cache` on context so keys cannot collide across tenants. Read it with `tenancy.TenantCache(ctx)`. |
| `bootstrappers.Filesystem` | Namespaces storage under `tenants/{tenantID}/`. Helpers such as `tenancy.StoragePath` reject `..` path escapes. |
| `bootstrappers.Queue` | Attaches the tenant id for job metadata so queued work can re-enter the same tenant context. |
| `bootstrappers.Session` | Prefixes session keys with `tenant:{id}` so browser sessions do not leak between tenants on a shared cookie domain. |

## Opt-in: RootURL

`bootstrappers.RootURL` is **not** in the default set. Add it when you need a
tenant absolute root (`scheme://tenant-host`) on context for mail, jobs, or
links outside the current request host. Scheme and port come from `APP_URL`;
the host comes from `tenant.Domain` (single-domain) or the first `domains` row.

```go
tenancy.New(func(cfg *tenancy.Config) {
    cfg.Bootstrappers = []tenancy.Bootstrapper{
        bootstrappers.RootURL{}, // AppURL / SingleDomain wired in Register
        &bootstrappers.Database{},
        bootstrappers.Cache{},
        bootstrappers.Filesystem{},
        bootstrappers.Queue{},
        bootstrappers.Session{},
    }
})
```

Read with `tenancy.RootURL(ctx)`. `go.laravel.com/urls` has no context root
override; use this helper (or `Generator.WithRoot`) when building absolute
tenant URLs outside a request.

## Omitting the Session bootstrapper

The Session bootstrapper only records a `tenant:{id}` prefix for apps that
namespace session keys themselves. It does **not** isolate cookie jars.

If central and tenant routes share a cookie domain and you rely on a single
central auth session (for example WorkOS-style SSO that must remain valid
across tenant hosts), omit `bootstrappers.Session` from a custom
`Config.Bootstrappers` list and optionally apply `pkg.ScopeSessions()` on
tenant route groups so a session bound to one tenant cannot be reused on
another (mismatch → 403):

```go
route.Middleware(pkg.PreventCentral(), pkg.ByDomain(), pkg.ScopeSessions()).Group(func(route *routing.Router) {
    route.Get("/", tenantHome)
})
```

`ScopeSessions` is opt-in and never registered globally.

## Replacing or extending the set

Pass `Config.Bootstrappers` to replace the default list entirely. For multi-database apps, include (or re-add) `*bootstrappers.Database`; `Register` wires the package pool and URL resolver when those fields are nil.

```go
tenancy.New(func(cfg *tenancy.Config) {
    cfg.Bootstrappers = []tenancy.Bootstrapper{
        &bootstrappers.Database{}, // Pool/URL filled in during Register
        bootstrappers.Cache{},
        bootstrappers.Filesystem{},
        // omit Queue/Session if unused
        myMetricsBootstrapper{},
    }
})
```

## Custom bootstrapper

```go
type Bootstrapper interface {
    Bootstrap(ctx context.Context, tenant Tenant) (context.Context, error)
    Revert(ctx context.Context) context.Context
}
```

`Bootstrap` should return a derived context that carries whatever your feature needs. `Revert` should undo only what that instance bootstrapped. If `Bootstrap` fails, the package reverts earlier bootstrappers before returning the error.

Keep tenant identity and connections on context values. Do not write the “current tenant” into package-level variables.
