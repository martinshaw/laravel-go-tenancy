# Multi-database tenancy

Default mode. Each tenant has a database URL derived from:

1. `data.tenancy_db_url` if set, else
2. `TENANCY_DATABASE_TEMPLATE_URL` / `DATABASE_URL` with `{database}` or path rewrite, using `data.tenancy_db_name` or `NamePrefix + tenantID`

## Pooling

`database.Pool` keeps one `*db.DB` per tenant id with `MaxConnectionsPerTenant` (default 5). Connections open lazily. `DeleteTenant` closes the pool entry before dropping the database.

## Managers

`database.ManagerFor` selects Postgres, MySQL/MariaDB, or SQLite managers from the template URL scheme. SQLite treats each tenant as a separate file; create is a no-op until first connect.

## Permission-controlled PostgreSQL (opt-in)

By default the pool connects with the template/admin credentials. Set
`DatabaseConfig.PermissionControlled = true` or
`TENANCY_DATABASE_PERMISSION_CONTROLLED=true` to create a dedicated LOGIN role
per tenant database:

1. `CREATE DATABASE` + `CREATE ROLE … LOGIN PASSWORD` + `GRANT ALL ON DATABASE`
2. Persist `tenancy_db_username` / `tenancy_db_password` (URL still admin)
3. Run tenant migrations with the admin/template URL
4. `ALTER DATABASE … OWNER TO`, transfer `public` schema ownership (PostgreSQL 15+),
   rewrite `tenancy_db_url` so the pool connects as the tenant role

On delete the package closes the pool, drops the database, then drops the role.
PostgreSQL only; other drivers reject provisioning when the flag is on. Leave
the flag off (default) to keep template-credential pooling.

## Provisioning

`CreateTenant` (when `AutoProvision`) runs:

1. `CreateDatabase` (and role creation when permission-controlled)
2. `MigrateDatabase` with `Config.TenantMigrations`
3. `ApplyTenantDatabaseCredentials` (permission-controlled only)

Override with `Config.CreatePipeline` / `DeletePipeline`.
