package tenancy

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/db"

	"github.com/martinshaw/laravel-go-tenancy/herd"
	"github.com/martinshaw/laravel-go-tenancy/identification"
)

// Config holds package settings. Applications change it with New(...), or via
// TENANCY_* environment variables read in Register.
type Config struct {
	// Drivers are the database drivers used to open tenant pools. Pass the same
	// drivers listed in the application's Options.Drivers.
	Drivers []db.Driver

	// CentralDomains are hostnames that belong to the central application
	// (never treated as tenant domains/subdomains).
	CentralDomains []string

	// Database controls multi-database tenancy.
	Database DatabaseConfig

	// Identification controls how tenants are resolved from HTTP requests.
	Identification IdentificationConfig

	// Bootstrappers run in order on Initialize and reverse on End.
	Bootstrappers []Bootstrapper

	// TenantMigrations are schema migrations applied to each tenant database.
	TenantMigrations []db.Migration

	// TenantSeed runs inside an initialized tenant context for tenants:seed.
	TenantSeed func(ctx context.Context) error

	// CreatePipeline runs after a tenant is created (multi-DB provisioning).
	CreatePipeline []Job

	// DeletePipeline runs before a tenant row is removed (multi-DB teardown).
	DeletePipeline []Job

	// MigrateConcurrency caps parallel tenant migrate/rollback workers.
	MigrateConcurrency int

	// SingleDatabase disables multi-database managers and the Database
	// bootstrapper expectation; apps use BelongsToTenant scoping instead.
	SingleDatabase bool

	// AutoProvision runs CreatePipeline when a tenant is created through the
	// package helpers (CreateTenant).
	AutoProvision bool

	// AutoTeardown runs DeletePipeline when a tenant is deleted through the
	// package helpers (DeleteTenant).
	AutoTeardown bool

	// Herd controls optional Laravel Herd site aliases for tenant domains in
	// the local environment. See docs/herd.md.
	Herd HerdConfig
}

// HerdConfig configures automatic Laravel Herd aliases for tenant domains.
//
// When Enabled (default true) and Herd is detected in an allowed environment
// (default APP_ENV=local), CreateDomain / CreateTenant rewrite hostnames onto
// the Herd TLD (tenant.example.com → tenant.example.com.test), run
// `herd link`, and DeleteDomain / DeleteTenant run `herd unlink`. Opt out with
// TENANCY_HERD_ALIASES=false. Failures are soft: domain CRUD still succeeds.
type HerdConfig struct {
	// Enabled turns automatic Herd domain rewrite and aliases on or off.
	// Default true; effective only when Herd is detected. Set
	// TENANCY_HERD_ALIASES=false to opt out.
	Enabled bool

	// Binary is the Herd CLI name or path (default "herd").
	// Override with TENANCY_HERD_BINARY.
	Binary string

	// TLD is appended to tenant hostnames when Herd aliases are active
	// (default "test"). Herd's `link` command appends the same TLD to the
	// alias name. Override with TENANCY_HERD_TLD.
	TLD string

	// Environments lists APP_ENV values where aliases run. Empty means only
	// "local". Comma-separated override: TENANCY_HERD_ENVIRONMENTS.
	Environments []string

	// Runner overrides CLI execution. Nil uses the real Herd binary.
	// Intended for tests.
	Runner herd.Runner
}

// DatabaseConfig configures tenant database URLs and pools.
type DatabaseConfig struct {
	// TemplateURL builds tenant database URLs. Use {database} as the database
	// name placeholder. When empty, the application's DATABASE_URL is used as
	// a template (scheme/user/host) and only the path/database name changes.
	TemplateURL string

	// NamePrefix prefixes generated tenant database names.
	NamePrefix string

	// MaxConnectionsPerTenant limits each tenant pool (default 5).
	MaxConnectionsPerTenant int

	// IdleTimeout for unused pooled connections (default 5m).
	IdleTimeout time.Duration

	// PermissionControlled enables per-tenant PostgreSQL LOGIN roles. After
	// creating a tenant database the package creates a role, grants ownership
	// (including public schema on PostgreSQL 15+), and rewrites tenancy_db_url
	// so the pool connects as that role. Credentials are stored on tenant data
	// as tenancy_db_username / tenancy_db_password. Opt-in; default false.
	// PostgreSQL only — other drivers reject provisioning when this is true.
	PermissionControlled bool
}

// IdentificationConfig configures resolvers and middleware defaults.
type IdentificationConfig struct {
	// Header is the request header for request-data identification (default X-Tenant).
	Header string
	// QueryParameter is the query key (default tenant). Empty disables.
	QueryParameter string
	// Cookie is the cookie name (default tenant). Empty disables.
	Cookie string
	// PathParameter is the route parameter name for path identification (default tenant).
	PathParameter string
	// TenantColumn is the tenants-table column used for path/request lookup
	// (empty = id).
	TenantColumn string
	// ResolverCache enables caching of successful resolves.
	ResolverCache bool
	// ResolverCacheTTL is the cache lifetime (default 1h).
	ResolverCacheTTL time.Duration
	// SingleDomainTenants looks up domains on tenants.domain instead of domains.
	SingleDomainTenants bool

	// EarlyIdentification registers EarlyIdentify on the Web and API stacks so
	// tenancy can initialize before route handlers (and path params are
	// available). Opt-in; default false keeps fail-closed route middleware.
	EarlyIdentification bool
	// EarlyStrategy selects how EarlyIdentify / Universal resolve tenants
	// (default domain).
	EarlyStrategy identification.Strategy
	// DefaultRouteMode is used when a route has no CentralRoute / TenantRoute /
	// UniversalRoute marker (default tenant = fail closed).
	DefaultRouteMode identification.RouteMode
}

func defaultConfig() Config {
	return Config{
		CentralDomains:     nil,
		MigrateConcurrency: 4,
		AutoProvision:      true,
		AutoTeardown:       true,
		Herd: HerdConfig{
			Enabled: true,
			Binary:  "herd",
			TLD:     "test",
		},
		Database: DatabaseConfig{
			NamePrefix:              "tenant",
			MaxConnectionsPerTenant: 5,
			IdleTimeout:             5 * time.Minute,
		},
		Identification: IdentificationConfig{
			Header:           "X-Tenant",
			QueryParameter:   "tenant",
			Cookie:           "tenant",
			PathParameter:    "tenant",
			ResolverCacheTTL: time.Hour,
			EarlyStrategy:    identification.StrategyDomain,
			DefaultRouteMode: identification.ModeTenant,
		},
	}
}

func (c *Config) applyEnv(env *config.Env) {
	if domains := env.String("TENANCY_CENTRAL_DOMAINS", ""); domains != "" {
		c.CentralDomains = splitCSV(domains)
	}
	c.Database.TemplateURL = env.String("TENANCY_DATABASE_TEMPLATE_URL", c.Database.TemplateURL)
	c.Database.NamePrefix = env.String("TENANCY_DATABASE_NAME_PREFIX", c.Database.NamePrefix)
	c.Database.MaxConnectionsPerTenant = env.Int("TENANCY_DATABASE_MAX_CONNECTIONS", c.Database.MaxConnectionsPerTenant)
	c.Database.PermissionControlled = env.Bool("TENANCY_DATABASE_PERMISSION_CONTROLLED", c.Database.PermissionControlled)
	c.MigrateConcurrency = env.Int("TENANCY_MIGRATE_CONCURRENCY", c.MigrateConcurrency)
	c.SingleDatabase = env.Bool("TENANCY_SINGLE_DATABASE", c.SingleDatabase)
	c.Identification.Header = env.String("TENANCY_HEADER", c.Identification.Header)
	c.Identification.QueryParameter = env.String("TENANCY_QUERY_PARAMETER", c.Identification.QueryParameter)
	c.Identification.Cookie = env.String("TENANCY_COOKIE", c.Identification.Cookie)
	c.Identification.PathParameter = env.String("TENANCY_PATH_PARAMETER", c.Identification.PathParameter)
	c.Identification.TenantColumn = env.String("TENANCY_TENANT_COLUMN", c.Identification.TenantColumn)
	c.Identification.ResolverCache = env.Bool("TENANCY_RESOLVER_CACHE", c.Identification.ResolverCache)
	c.Identification.SingleDomainTenants = env.Bool("TENANCY_SINGLE_DOMAIN_TENANTS", c.Identification.SingleDomainTenants)
	c.Identification.EarlyIdentification = env.Bool("TENANCY_EARLY_IDENTIFICATION", c.Identification.EarlyIdentification)
	if strategy := env.String("TENANCY_EARLY_STRATEGY", ""); strategy != "" {
		c.Identification.EarlyStrategy = identification.Strategy(strategy)
	}
	if mode := env.String("TENANCY_DEFAULT_ROUTE_MODE", ""); mode != "" {
		c.Identification.DefaultRouteMode = identification.RouteMode(mode)
	}
	c.Herd.Enabled = env.Bool("TENANCY_HERD_ALIASES", c.Herd.Enabled)
	c.Herd.Binary = env.String("TENANCY_HERD_BINARY", c.Herd.Binary)
	if tld := env.String("TENANCY_HERD_TLD", ""); tld != "" {
		c.Herd.TLD = strings.TrimPrefix(strings.ToLower(tld), ".")
	}
	if envs := env.String("TENANCY_HERD_ENVIRONMENTS", ""); envs != "" {
		c.Herd.Environments = splitCSV(envs)
	}
}

func (c Config) validate() error {
	if c.Database.MaxConnectionsPerTenant < 1 {
		return fmt.Errorf("tenancy: MaxConnectionsPerTenant must be >= 1")
	}
	if c.MigrateConcurrency < 1 {
		return fmt.Errorf("tenancy: MigrateConcurrency must be >= 1")
	}
	for _, d := range c.CentralDomains {
		if strings.TrimSpace(d) == "" {
			return fmt.Errorf("tenancy: CentralDomains must not contain empty values")
		}
	}
	if c.Identification.EarlyIdentification {
		switch c.Identification.EarlyStrategy {
		case "", identification.StrategyDomain, identification.StrategySubdomain,
			identification.StrategyDomainOrSubdomain, identification.StrategyPath,
			identification.StrategyRequestData, identification.StrategyOrigin:
		default:
			return fmt.Errorf("tenancy: unknown EarlyStrategy %q", c.Identification.EarlyStrategy)
		}
		switch c.Identification.DefaultRouteMode {
		case "", identification.ModeTenant, identification.ModeCentral, identification.ModeUniversal:
		default:
			return fmt.Errorf("tenancy: unknown DefaultRouteMode %q", c.Identification.DefaultRouteMode)
		}
		if c.Identification.EarlyStrategy == identification.StrategySubdomain && len(c.CentralDomains) == 0 {
			return fmt.Errorf("tenancy: EarlyStrategy subdomain requires CentralDomains")
		}
	}
	return nil
}

func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(strings.ToLower(p))
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
