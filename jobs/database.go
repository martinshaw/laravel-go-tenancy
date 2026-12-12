package jobs

import (
	"context"
	"fmt"

	"go.laravel.com/db"

	"github.com/martinshaw/laravel-go-tenancy/database"
	"github.com/martinshaw/laravel-go-tenancy/models"
)

// CreateDatabase creates the tenant's database using the configured manager.
// When Users is set (permission-controlled PostgreSQL), it also creates a
// LOGIN role and persists credentials on tenant data. The pool URL stays on
// admin credentials until ApplyTenantDatabaseCredentials runs after migrate.
type CreateDatabase struct {
	Manager database.Manager
	// Users, when non-nil, creates a per-tenant LOGIN role after the database.
	Users   database.UserManager
	NameFor func(tenant models.Tenant) string
	URLFor  func(tenant models.Tenant) (string, error)
	Persist func(ctx context.Context, tenant models.Tenant) error
}

func (CreateDatabase) Name() string { return "CreateDatabase" }

func (j CreateDatabase) Handle(ctx context.Context, tenant models.Tenant) error {
	if j.Manager == nil {
		return fmt.Errorf("CreateDatabase: manager is nil")
	}
	name := tenant.DatabaseName()
	if name == "" && j.NameFor != nil {
		name = j.NameFor(tenant)
		tenant.SetDatabaseName(name)
	}
	if name == "" {
		return fmt.Errorf("CreateDatabase: no database name for tenant %s", tenant.ID)
	}
	if err := j.Manager.CreateDatabase(ctx, name); err != nil {
		return err
	}

	if j.URLFor != nil {
		u, err := j.URLFor(tenant)
		if err != nil {
			return err
		}
		if tenant.Data.V == nil {
			tenant.Data.V = models.DataBag{}
		}
		tenant.Data.V["tenancy_db_url"] = u
	}

	if j.Users != nil {
		username := database.DefaultUsername(name)
		password, err := database.RandomPassword()
		if err != nil {
			return fmt.Errorf("CreateDatabase: generate password: %w", err)
		}
		if err := j.Users.CreateUser(ctx, username, password, name); err != nil {
			return err
		}
		if tenant.Data.V == nil {
			tenant.Data.V = models.DataBag{}
		}
		tenant.Data.V["tenancy_db_username"] = username
		tenant.Data.V["tenancy_db_password"] = password
	}

	if j.Persist != nil {
		return j.Persist(ctx, tenant)
	}
	return nil
}

// MigrateDatabase runs tenant migrations against the tenant database.
type MigrateDatabase struct {
	Open       func(ctx context.Context, tenant models.Tenant) (*db.DB, error)
	Migrations []db.Migration
}

func (MigrateDatabase) Name() string { return "MigrateDatabase" }

func (j MigrateDatabase) Handle(ctx context.Context, tenant models.Tenant) error {
	if j.Open == nil {
		return fmt.Errorf("MigrateDatabase: Open is nil")
	}
	conn, err := j.Open(ctx, tenant)
	if err != nil {
		return err
	}
	_, err = db.Migrator{DB: conn, Migrations: j.Migrations}.Migrate(ctx)
	return err
}

// SeedDatabase runs an optional seeder against the tenant database.
type SeedDatabase struct {
	Open func(ctx context.Context, tenant models.Tenant) (*db.DB, error)
	Seed func(ctx context.Context) error
}

func (SeedDatabase) Name() string { return "SeedDatabase" }

func (j SeedDatabase) Handle(ctx context.Context, tenant models.Tenant) error {
	if j.Seed == nil {
		return nil
	}
	conn, err := j.Open(ctx, tenant)
	if err != nil {
		return err
	}
	return j.Seed(conn.Context(ctx))
}

// ApplyTenantDatabaseCredentials promotes the tenant LOGIN role to database
// owner, transfers public schema ownership, and rewrites tenancy_db_url so the
// pool connects as that role. Run after MigrateDatabase.
type ApplyTenantDatabaseCredentials struct {
	Users     database.UserManager
	OpenAdmin func(ctx context.Context, databaseURL string) (*db.DB, error)
	Persist   func(ctx context.Context, tenant models.Tenant) error
}

func (ApplyTenantDatabaseCredentials) Name() string { return "ApplyTenantDatabaseCredentials" }

func (j ApplyTenantDatabaseCredentials) Handle(ctx context.Context, tenant models.Tenant) error {
	if tenant.Data.V == nil {
		return nil
	}
	username, _ := tenant.Data.V["tenancy_db_username"].(string)
	password, _ := tenant.Data.V["tenancy_db_password"].(string)
	adminURL, _ := tenant.Data.V["tenancy_db_url"].(string)
	if username == "" || password == "" || adminURL == "" {
		return nil
	}
	name := tenant.DatabaseName()
	if name == "" {
		name = database.DefaultUsername(username)
	}
	if j.Users != nil {
		if err := j.Users.PromoteUser(ctx, username, name); err != nil {
			return err
		}
		if j.OpenAdmin != nil {
			conn, err := j.OpenAdmin(ctx, adminURL)
			if err != nil {
				return fmt.Errorf("ApplyTenantDatabaseCredentials: open admin: %w", err)
			}
			if err := database.TransferPublicSchemaOwner(ctx, conn, username); err != nil {
				_ = conn.Close()
				return fmt.Errorf("ApplyTenantDatabaseCredentials: transfer public schema: %w", err)
			}
			_ = conn.Close()
		}
	}
	rewritten, err := database.WithUserPassword(adminURL, username, password)
	if err != nil {
		return err
	}
	tenant.Data.V["tenancy_db_url"] = rewritten
	if j.Persist != nil {
		return j.Persist(ctx, tenant)
	}
	return nil
}

// DeleteDatabase drops the tenant database and closes its pool entry.
// When Users is set, the LOGIN role is dropped after the database.
type DeleteDatabase struct {
	Manager database.Manager
	Users   database.UserManager
	NameFor func(tenant models.Tenant) string
	Close   func(tenantID string) error
}

func (DeleteDatabase) Name() string { return "DeleteDatabase" }

func (j DeleteDatabase) Handle(ctx context.Context, tenant models.Tenant) error {
	if j.Close != nil {
		_ = j.Close(tenant.ID)
	}
	if j.Manager == nil {
		return nil
	}
	name := tenant.DatabaseName()
	if name == "" && j.NameFor != nil {
		name = j.NameFor(tenant)
	}
	if name == "" {
		return nil
	}
	if err := j.Manager.DeleteDatabase(ctx, name); err != nil {
		return err
	}
	if j.Users != nil {
		username := tenantUsername(tenant, name)
		if username != "" {
			if err := j.Users.DeleteUser(ctx, username); err != nil {
				return err
			}
		}
	}
	return nil
}

func tenantUsername(tenant models.Tenant, fallbackDB string) string {
	if tenant.Data.V != nil {
		if u, ok := tenant.Data.V["tenancy_db_username"].(string); ok && u != "" {
			return u
		}
	}
	if fallbackDB != "" {
		return database.DefaultUsername(fallbackDB)
	}
	return ""
}
