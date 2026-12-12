package database

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"

	"go.laravel.com/db"
)

// UserManager extends Manager with per-tenant database login roles. Used when
// DatabaseConfig.PermissionControlled is enabled for PostgreSQL.
type UserManager interface {
	Manager
	CreateUser(ctx context.Context, username, password, database string) error
	PromoteUser(ctx context.Context, username, database string) error
	DeleteUser(ctx context.Context, username string) error
}

// PermissionControlledPostgresManager creates a LOGIN role per tenant database,
// grants ownership, and drops the role on delete. Requires a privileged admin
// connection (typically the template/central URL user).
type PermissionControlledPostgresManager struct {
	DB *db.DB
}

// CreateDatabase creates the database only (role creation happens via CreateUser).
func (m PermissionControlledPostgresManager) CreateDatabase(ctx context.Context, name string) error {
	return PostgresManager{DB: m.DB}.CreateDatabase(ctx, name)
}

// DeleteDatabase drops the database (role deletion happens via DeleteUser).
func (m PermissionControlledPostgresManager) DeleteDatabase(ctx context.Context, name string) error {
	return PostgresManager{DB: m.DB}.DeleteDatabase(ctx, name)
}

// DatabaseExists reports whether the named database exists.
func (m PermissionControlledPostgresManager) DatabaseExists(ctx context.Context, name string) (bool, error) {
	return PostgresManager{DB: m.DB}.DatabaseExists(ctx, name)
}

// CreateUser creates a LOGIN role and grants it the database. Ownership
// transfer is deferred to PromoteUser so admin migrations can still run.
func (m PermissionControlledPostgresManager) CreateUser(ctx context.Context, username, password, database string) error {
	if err := validateIdent(username); err != nil {
		return fmt.Errorf("username: %w", err)
	}
	if err := validateIdent(database); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	if password == "" {
		return fmt.Errorf("password is required")
	}
	quotedUser := quotePG(username)
	quotedDB := quotePG(database)
	quotedPass := quotePGLiteral(password)

	_, err := m.DB.Exec(ctx, "create role "+quotedUser+" login password "+quotedPass)
	if err != nil {
		return err
	}
	_, err = m.DB.Exec(ctx, "grant all privileges on database "+quotedDB+" to "+quotedUser)
	return err
}

// PromoteUser transfers database ownership to the tenant role. Call after
// migrations; follow with TransferPublicSchemaOwner on a connection to the
// tenant database (PostgreSQL 15+).
func (m PermissionControlledPostgresManager) PromoteUser(ctx context.Context, username, database string) error {
	if err := validateIdent(username); err != nil {
		return fmt.Errorf("username: %w", err)
	}
	if err := validateIdent(database); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	_, err := m.DB.Exec(ctx, "alter database "+quotePG(database)+" owner to "+quotePG(username))
	return err
}

// TransferPublicSchemaOwner sets the public schema owner on the database that
// conn is connected to (PostgreSQL 15+). Call after PromoteUser while connected
// as an admin role to the new tenant database.
func TransferPublicSchemaOwner(ctx context.Context, conn *db.DB, username string) error {
	if conn == nil {
		return fmt.Errorf("connection is nil")
	}
	if err := validateIdent(username); err != nil {
		return err
	}
	_, err := conn.Exec(ctx, "alter schema public owner to "+quotePG(username))
	return err
}

// DeleteUser drops a LOGIN role (after reassigning/dropping owned objects).
func (m PermissionControlledPostgresManager) DeleteUser(ctx context.Context, username string) error {
	if err := validateIdent(username); err != nil {
		return err
	}
	quoted := quotePG(username)
	_, _ = m.DB.Exec(ctx, "reassign owned by "+quoted+" to current_user")
	_, _ = m.DB.Exec(ctx, "drop owned by "+quoted)
	_, err := m.DB.Exec(ctx, "drop role if exists "+quoted)
	return err
}

// ManagerForPermissionControlled returns a UserManager when the template URL
// (or central dialect) is PostgreSQL. Other schemes return an error because
// permission-controlled tenancy is PostgreSQL-only.
func ManagerForPermissionControlled(central *db.DB, templateURL string) (UserManager, error) {
	scheme := schemeOf(templateURL)
	if scheme == "" && central != nil {
		switch central.Dialect() {
		case db.Postgres:
			scheme = "postgres"
		}
	}
	switch strings.ToLower(scheme) {
	case "postgres", "postgresql", "pgx":
		return PermissionControlledPostgresManager{DB: central}, nil
	default:
		return nil, fmt.Errorf("permission-controlled tenant databases require PostgreSQL (got scheme %q)", scheme)
	}
}

// WithUserPassword rewrites a database URL so the pool connects as user/password.
func WithUserPassword(rawURL, user, password string) (string, error) {
	if rawURL == "" {
		return "", fmt.Errorf("database URL is empty")
	}
	if user == "" {
		return "", fmt.Errorf("username is empty")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("parse database URL: %w", err)
	}
	u.User = url.UserPassword(user, password)
	return u.String(), nil
}

// RandomPassword returns a URL-safe random password for tenant DB roles.
func RandomPassword() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// DefaultUsername builds a role name from the database name (validated ident).
func DefaultUsername(databaseName string) string {
	return databaseName
}

func quotePGLiteral(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}
