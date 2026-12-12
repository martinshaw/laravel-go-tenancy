package tenancy

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/model"
	"go.laravel.com/routing"

	"github.com/martinshaw/laravel-go-tenancy/bootstrappers"
	"github.com/martinshaw/laravel-go-tenancy/database"
	"github.com/martinshaw/laravel-go-tenancy/events"
	"github.com/martinshaw/laravel-go-tenancy/herd"
	"github.com/martinshaw/laravel-go-tenancy/identification"
	"github.com/martinshaw/laravel-go-tenancy/jobs"
	"github.com/martinshaw/laravel-go-tenancy/migrations"
	"github.com/martinshaw/laravel-go-tenancy/models"
	"github.com/martinshaw/laravel-go-tenancy/pipeline"
)

// Package is the Laravel Go multi-tenancy package.
type Package struct {
	configure []func(*Config)
	cfg       Config
	pool      *database.Pool
	template  string
	basePath  string
	appURL    string
	appEnv    config.Environment
	herd      *herd.Syncer
}

// New returns the package. Each configure function changes settings after they
// are read from the environment.
func New(configure ...func(*Config)) *Package {
	return &Package{configure: configure}
}

// From returns the Package installed on ctx's application.
func From(ctx context.Context) *Package {
	return laravel.ServicesOf[*Package](ctx)
}

// Config returns the resolved configuration.
func (p *Package) Config() Config { return p.cfg }

// Pool returns the tenant database pool.
func (p *Package) Pool() *database.Pool { return p.pool }

// Register installs the package in an application.
func (p *Package) Register(app *laravel.Registrar) error {
	cfg := defaultConfig()
	cfg.applyEnv(app.Env())
	for _, change := range p.configure {
		change(&cfg)
	}
	if err := cfg.validate(); err != nil {
		return err
	}
	if !cfg.SingleDatabase && len(cfg.Drivers) == 0 {
		return fmt.Errorf("tenancy: Config.Drivers is required for multi-database tenancy (pass the same drivers as Options.Drivers)")
	}

	appCfg := app.Config()
	p.template = cfg.Database.TemplateURL
	if p.template == "" {
		p.template = appCfg.Database.URL
	}
	p.basePath = appCfg.App.BasePath
	p.appURL = appCfg.App.URL
	p.appEnv = appCfg.App.Env
	p.pool = database.NewPool(cfg.Drivers, cfg.Database.MaxConnectionsPerTenant, cfg.Database.IdleTimeout, p.basePath)
	p.herd = &herd.Syncer{
		Enabled:      cfg.Herd.Enabled,
		Binary:       cfg.Herd.Binary,
		TLD:          cfg.Herd.TLD,
		Env:          p.appEnv,
		Environments: cfg.Herd.Environments,
		BasePath:     p.basePath,
		Runner:       cfg.Herd.Runner,
	}

	if len(cfg.Bootstrappers) == 0 {
		if cfg.SingleDatabase {
			cfg.Bootstrappers = []Bootstrapper{
				bootstrappers.Cache{},
				bootstrappers.Filesystem{},
				bootstrappers.Queue{},
				bootstrappers.Session{},
			}
		} else {
			cfg.Bootstrappers = p.defaultBootstrappers()
		}
	} else {
		cfg.Bootstrappers = p.wireBootstrappers(cfg.Bootstrappers)
	}
	p.cfg = cfg

	app.Services(p)
	app.Migrations(migrations.All...)
	app.Commands(
		&ListTenants{Package: p},
		&MigrateTenants{Package: p},
		&MigrateFreshTenants{Package: p},
		&SeedTenants{Package: p},
	)
	if cfg.Identification.EarlyIdentification {
		// Always re-bind: Laravel may call Register more than once across
		// fresh Registrars (e.g. test refresh). Append is correct for a new
		// stack; Replace keeps a single instance if the type is already present.
		early := p.EarlyIdentify()
		app.Middleware(func(m *laravel.Middleware) {
			if !m.Web.Replace(early) {
				m.Web.Append(early)
			}
			if !m.API.Replace(early) {
				m.API.Append(early)
			}
		})
	}
	return nil
}

func (p *Package) defaultBootstrappers() []Bootstrapper {
	return []Bootstrapper{
		&bootstrappers.Database{Pool: p.pool, URL: p.tenantURL},
		bootstrappers.Cache{},
		bootstrappers.Filesystem{},
		bootstrappers.Queue{},
		bootstrappers.Session{},
	}
}

func (p *Package) wireBootstrappers(list []Bootstrapper) []Bootstrapper {
	out := make([]Bootstrapper, 0, len(list))
	for _, b := range list {
		switch v := b.(type) {
		case *bootstrappers.Database:
			if v.Pool == nil {
				v.Pool = p.pool
			}
			if v.URL == nil {
				v.URL = p.tenantURL
			}
			out = append(out, v)
		case bootstrappers.RootURL:
			if v.AppURL == "" {
				v.AppURL = p.appURL
			}
			if v.Central == nil {
				v.Central = Central
			}
			v.SingleDomain = p.cfg.Identification.SingleDomainTenants
			out = append(out, v)
		case *bootstrappers.RootURL:
			if v.AppURL == "" {
				v.AppURL = p.appURL
			}
			if v.Central == nil {
				v.Central = Central
			}
			v.SingleDomain = p.cfg.Identification.SingleDomainTenants
			out = append(out, v)
		default:
			out = append(out, b)
		}
	}
	return out
}

func (p *Package) tenantURL(tenant models.Tenant) (string, error) {
	if u := tenant.DatabaseURL(); u != "" {
		return u, nil
	}
	name := tenant.DatabaseName()
	if name == "" {
		name = database.DefaultDatabaseName(p.cfg.Database.NamePrefix, tenant.ID)
	}
	return database.BuildURL(p.cfg.Database.TemplateURL, p.template, name)
}

func (p *Package) tenantName(tenant models.Tenant) string {
	if name := tenant.DatabaseName(); name != "" {
		return name
	}
	return database.DefaultDatabaseName(p.cfg.Database.NamePrefix, tenant.ID)
}

// Finder returns an identification finder configured from package settings.
func (p *Package) Finder() identification.Finder {
	return identification.Finder{
		Column:       p.cfg.Identification.TenantColumn,
		SingleDomain: p.cfg.Identification.SingleDomainTenants,
		Cache:        p.cfg.Identification.ResolverCache,
		CacheTTL:     p.cfg.Identification.ResolverCacheTTL,
	}
}

// ByDomain returns domain identification middleware wired to this package.
func (p *Package) ByDomain() identification.InitializeTenancyByDomain {
	return identification.InitializeTenancyByDomain{
		Finder:     p.Finder(),
		Initialize: p.Initialize,
		Central:    p.cfg.CentralDomains,
		CentralCtx: Central,
	}
}

// BySubdomain returns subdomain identification middleware.
func (p *Package) BySubdomain() identification.InitializeTenancyBySubdomain {
	return identification.InitializeTenancyBySubdomain{
		Finder:     p.Finder(),
		Initialize: p.Initialize,
		Central:    p.cfg.CentralDomains,
		CentralCtx: Central,
	}
}

// ByDomainOrSubdomain returns combined domain/subdomain middleware.
func (p *Package) ByDomainOrSubdomain() identification.InitializeTenancyByDomainOrSubdomain {
	return identification.InitializeTenancyByDomainOrSubdomain{
		Finder:     p.Finder(),
		Initialize: p.Initialize,
		Central:    p.cfg.CentralDomains,
		CentralCtx: Central,
	}
}

// ByPath returns path identification middleware.
func (p *Package) ByPath() identification.InitializeTenancyByPath {
	return identification.InitializeTenancyByPath{
		Finder:     p.Finder(),
		Initialize: p.Initialize,
		Parameter:  p.cfg.Identification.PathParameter,
		CentralCtx: Central,
	}
}

// ByRequestData returns header/query/cookie identification middleware.
func (p *Package) ByRequestData() identification.InitializeTenancyByRequestData {
	return identification.InitializeTenancyByRequestData{
		Finder:         p.Finder(),
		Initialize:     p.Initialize,
		Header:         p.cfg.Identification.Header,
		QueryParameter: p.cfg.Identification.QueryParameter,
		Cookie:         p.cfg.Identification.Cookie,
		CentralCtx:     Central,
	}
}

// ByOriginHeader returns Origin-header identification middleware.
func (p *Package) ByOriginHeader() identification.InitializeTenancyByOriginHeader {
	return identification.InitializeTenancyByOriginHeader{
		Finder:     p.Finder(),
		Initialize: p.Initialize,
		Central:    p.cfg.CentralDomains,
		CentralCtx: Central,
	}
}

// PreventCentral returns middleware that blocks central hosts on tenant routes.
func (p *Package) PreventCentral() identification.PreventAccessFromUnwantedDomains {
	return identification.PreventAccessFromUnwantedDomains{Central: p.cfg.CentralDomains}
}

// OnCentral registers routes on a Domain-scoped router for every host in
// CentralDomains. Use this when central and tenant share a method+path without
// early identification, instead of calling route.Domain for each host:
//
//	pkg.OnCentral(route, func(route *routing.Router) {
//		route.Get("/", centralHome)
//	})
func (p *Package) OnCentral(route *routing.Router, register func(*routing.Router)) {
	if route == nil || register == nil {
		return
	}
	for _, host := range p.cfg.CentralDomains {
		host = identification.NormalizeHost(host)
		if host == "" {
			continue
		}
		register(route.Domain(host))
	}
}

// EarlyIdentify returns early identification middleware wired to this package.
// Prefer enabling Identification.EarlyIdentification so Register installs it on
// the Web and API stacks automatically.
func (p *Package) EarlyIdentify() identification.EarlyIdentify {
	mode := p.cfg.Identification.DefaultRouteMode
	if mode == "" {
		mode = identification.ModeTenant
	}
	strategy := p.cfg.Identification.EarlyStrategy
	if strategy == "" {
		strategy = identification.StrategyDomain
	}
	return identification.EarlyIdentify{
		Finder:             p.Finder(),
		Initialize:         p.Initialize,
		Strategy:           strategy,
		Central:            p.cfg.CentralDomains,
		PathParameter:      p.cfg.Identification.PathParameter,
		Header:             p.cfg.Identification.Header,
		QueryParameter:     p.cfg.Identification.QueryParameter,
		Cookie:             p.cfg.Identification.Cookie,
		DefaultMode:        mode,
		CentralCtx:         Central,
		AlreadyInitialized: Initialized,
	}
}

// Universal returns middleware that initializes tenancy when a tenant can be
// resolved and continues centrally otherwise. Use on specific routes without
// enabling EarlyIdentification.
func (p *Package) Universal() identification.Universal {
	strategy := p.cfg.Identification.EarlyStrategy
	if strategy == "" {
		strategy = identification.StrategyDomain
	}
	return identification.Universal{
		Finder:             p.Finder(),
		Initialize:         p.Initialize,
		Strategy:           strategy,
		Central:            p.cfg.CentralDomains,
		PathParameter:      p.cfg.Identification.PathParameter,
		Header:             p.cfg.Identification.Header,
		QueryParameter:     p.cfg.Identification.QueryParameter,
		Cookie:             p.cfg.Identification.Cookie,
		CentralCtx:         Central,
		AlreadyInitialized: Initialized,
	}
}

// CentralRoute marks a route (or group) as central under early identification.
func (p *Package) CentralRoute() identification.CentralRoute {
	return identification.CentralRoute{}
}

// TenantRoute marks a route (or group) as tenant-required under early identification.
func (p *Package) TenantRoute() identification.TenantRoute {
	return identification.TenantRoute{}
}

// UniversalRoute marks a route (or group) as universal under early identification.
func (p *Package) UniversalRoute() identification.UniversalRoute {
	return identification.UniversalRoute{}
}

// EnsureTenant denies requests that reach a handler without an initialized tenant.
func (p *Package) EnsureTenant() identification.EnsureInitialized {
	return identification.EnsureInitialized{Check: Initialized}
}

// ScopeSessions returns opt-in middleware that binds the HTTP session to the
// current tenant id (session key tenancy_tenant_id). Apply on tenant route
// groups after StartSession; not registered globally.
func (p *Package) ScopeSessions() identification.ScopeSessions {
	return identification.ScopeSessions{
		TenantFrom: TenantFrom,
	}
}

// CreateTenant creates a tenant row and runs the create pipeline when enabled.
// When tenant.Domain is set, it may be rewritten onto the Herd TLD in local
// Herd setups (tenant.example.com → tenant.example.com.test) so redirects that
// use tenant.Domain hit the real local hostname. See docs/herd.md.
func (p *Package) CreateTenant(ctx context.Context, tenant *models.Tenant) error {
	if tenant.ID == "" {
		return fmt.Errorf("tenancy: tenant id is required")
	}
	if tenant.DatabaseName() == "" && !p.cfg.SingleDatabase {
		tenant.SetDatabaseName(p.tenantName(*tenant))
	}
	if tenant.Domain != nil && *tenant.Domain != "" {
		local := p.LocalDomain(*tenant.Domain)
		if identification.IsCentral(local, p.cfg.CentralDomains) {
			return fmt.Errorf("tenancy: domain %q is a central domain", local)
		}
		tenant.Domain = &local
	}
	central := Central(ctx)
	if err := model.Create(central, tenant); err != nil {
		return err
	}
	if tenant.Domain != nil && *tenant.Domain != "" {
		p.ensureHerdAlias(ctx, *tenant.Domain)
	}
	if p.cfg.AutoProvision && !p.cfg.SingleDatabase {
		if err := p.Provision(central, *tenant); err != nil {
			return err
		}
	}
	_ = event.Dispatch(ctx, events.TenantCreated{Tenant: *tenant})
	return nil
}

// CreateDomain attaches a domain to a tenant (multi-domain mode).
// When Herd aliases are active, host is rewritten onto the Herd TLD before
// insert (tenant.example.com → tenant.example.com.test) and a site alias is
// linked. The returned string is the stored hostname; use it for redirects.
func (p *Package) CreateDomain(ctx context.Context, tenantID, host string) (string, error) {
	host = identification.NormalizeHost(host)
	if host == "" {
		return "", fmt.Errorf("tenancy: invalid domain")
	}
	host = p.LocalDomain(host)
	if identification.IsCentral(host, p.cfg.CentralDomains) {
		return "", fmt.Errorf("tenancy: domain %q is a central domain", host)
	}
	d := models.Domain{Domain: host, TenantID: tenantID}
	if err := model.Create(Central(ctx), &d); err != nil {
		return "", err
	}
	_ = event.Dispatch(ctx, events.DomainCreated{Domain: d})
	p.ensureHerdAlias(ctx, host)
	return host, nil
}

// DeleteDomain removes a hostname from the domains table and, when applicable,
// unlinks the matching Laravel Herd site alias. host may be the production
// name or the local Herd form (tenant.example.com or tenant.example.com.test).
func (p *Package) DeleteDomain(ctx context.Context, host string) error {
	host = identification.NormalizeHost(host)
	if host == "" {
		return fmt.Errorf("tenancy: invalid domain")
	}
	central := Central(ctx)
	existing, err := p.findDomain(central, host)
	if err != nil {
		return err
	}
	if _, err := model.Query[models.Domain]().WhereEq("domain", existing.Domain).Delete(central); err != nil {
		return err
	}
	_ = event.Dispatch(ctx, events.DomainDeleted{Domain: existing})
	p.removeHerdAlias(ctx, existing.Domain)
	identification.InvalidateTenant(central, models.Tenant{ID: existing.TenantID}, existing.Domain)
	return nil
}

// UpdateDomain renames a hostname on the domains table. When Herd aliases are
// active, newHost is rewritten onto the Herd TLD, the old alias is unlinked,
// and the new alias is linked. Invalidates resolver cache entries for both
// hosts and dispatches events.DomainUpdated. Returns the stored new hostname.
func (p *Package) UpdateDomain(ctx context.Context, oldHost, newHost string) (string, error) {
	oldHost = identification.NormalizeHost(oldHost)
	newHost = identification.NormalizeHost(newHost)
	if oldHost == "" || newHost == "" {
		return "", fmt.Errorf("tenancy: invalid domain")
	}
	central := Central(ctx)
	existing, err := p.findDomain(central, oldHost)
	if err != nil {
		return "", err
	}
	storedNew := p.LocalDomain(newHost)
	if identification.IsCentral(storedNew, p.cfg.CentralDomains) {
		return "", fmt.Errorf("tenancy: domain %q is a central domain", storedNew)
	}
	if storedNew == existing.Domain {
		return storedNew, nil
	}
	if _, err := model.Query[models.Domain]().WhereEq("domain", existing.Domain).Update(central, db.Values{
		"domain": storedNew,
	}); err != nil {
		return "", err
	}
	updated := existing
	updated.Domain = storedNew
	p.removeHerdAlias(ctx, existing.Domain)
	p.ensureHerdAlias(ctx, storedNew)
	identification.InvalidateTenant(central, models.Tenant{ID: existing.TenantID}, existing.Domain, storedNew)
	_ = event.Dispatch(ctx, events.DomainUpdated{OldDomain: existing, NewDomain: updated})
	return storedNew, nil
}

// LocalDomain returns the hostname to store and redirect to when Herd aliases
// are active. Otherwise returns host unchanged.
func (p *Package) LocalDomain(host string) string {
	host = identification.NormalizeHost(host)
	if p.herd == nil {
		return host
	}
	return p.herd.LocalDomain(host)
}

// EnsureHerdAlias rewrites host onto the Herd TLD when aliases are active and
// runs `herd link`. Returns the local hostname (rewritten or unchanged).
// Soft-fails CLI errors the same way as CreateTenant / CreateDomain.
func (p *Package) EnsureHerdAlias(ctx context.Context, host string) string {
	host = identification.NormalizeHost(host)
	if host == "" {
		return ""
	}
	local := p.LocalDomain(host)
	p.ensureHerdAlias(ctx, local)
	return local
}

// HerdActive reports whether Herd domain rewrite and aliases are in effect.
func (p *Package) HerdActive() bool {
	return p.herd != nil && p.herd.Active()
}

func (p *Package) findDomain(ctx context.Context, host string) (models.Domain, error) {
	candidates := []string{host}
	if local := p.LocalDomain(host); local != host {
		candidates = append([]string{local}, candidates...)
	}
	// Also try stripping a trailing Herd TLD so deletes work with either form
	// even when Herd is no longer active in this process.
	if tld := p.cfg.Herd.TLD; tld != "" {
		suffix := "." + strings.TrimPrefix(strings.ToLower(tld), ".")
		if strings.HasSuffix(host, suffix) {
			candidates = append(candidates, strings.TrimSuffix(host, suffix))
		}
	}
	var last error
	seen := map[string]struct{}{}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if _, ok := seen[candidate]; ok {
			continue
		}
		seen[candidate] = struct{}{}
		d, err := model.Query[models.Domain]().WhereEq("domain", candidate).First(ctx)
		if err == nil {
			return d, nil
		}
		last = err
	}
	if last != nil {
		return models.Domain{}, last
	}
	return models.Domain{}, fmt.Errorf("tenancy: domain %q not found", host)
}

// DeleteTenant runs teardown (if enabled), removes domain rows and Herd
// aliases for the tenant, then deletes the tenant row.
func (p *Package) DeleteTenant(ctx context.Context, tenant models.Tenant) error {
	central := Central(ctx)
	hosts := p.tenantHosts(central, tenant)
	if p.cfg.AutoTeardown && !p.cfg.SingleDatabase {
		if err := p.Teardown(central, tenant); err != nil {
			return err
		}
	}
	if _, err := model.Query[models.Domain]().WhereEq("tenant_id", tenant.ID).Delete(central); err != nil {
		return err
	}
	_, err := model.Query[models.Tenant]().WhereEq("id", tenant.ID).Delete(central)
	if err != nil {
		return err
	}
	for _, host := range hosts {
		p.removeHerdAlias(ctx, host)
	}
	_ = event.Dispatch(ctx, events.TenantDeleted{Tenant: tenant})
	return nil
}

func (p *Package) tenantHosts(ctx context.Context, tenant models.Tenant) []string {
	seen := map[string]struct{}{}
	var hosts []string
	add := func(host string) {
		host = identification.NormalizeHost(host)
		if host == "" {
			return
		}
		if _, ok := seen[host]; ok {
			return
		}
		seen[host] = struct{}{}
		hosts = append(hosts, host)
	}
	if tenant.Domain != nil {
		add(*tenant.Domain)
	}
	domains, err := model.Query[models.Domain]().WhereEq("tenant_id", tenant.ID).Get(ctx)
	if err == nil {
		for _, d := range domains {
			add(d.Domain)
		}
	}
	return hosts
}

func (p *Package) ensureHerdAlias(ctx context.Context, host string) {
	if p.herd == nil {
		return
	}
	if err := p.herd.Ensure(host); err != nil {
		softFailHerd(ctx, err)
	}
}

func (p *Package) removeHerdAlias(ctx context.Context, host string) {
	if p.herd == nil {
		return
	}
	if err := p.herd.Remove(host); err != nil {
		softFailHerd(ctx, err)
	}
}

func softFailHerd(ctx context.Context, err error) {
	wrapped := fmt.Errorf("tenancy: herd alias: %w", err)
	defer func() {
		if recover() != nil {
			slog.Default().WarnContext(ctx, "tenancy: herd alias failed", "error", err)
		}
	}()
	laravel.Report(ctx, wrapped)
}

// Provision runs the create pipeline for an existing tenant.
func (p *Package) Provision(ctx context.Context, tenant models.Tenant) error {
	return pipeline.Run(ctx, tenant, p.createJobs())
}

// Teardown runs the delete pipeline.
func (p *Package) Teardown(ctx context.Context, tenant models.Tenant) error {
	return pipeline.Run(ctx, tenant, p.deleteJobs())
}

func (p *Package) createJobs() []pipeline.Job {
	if len(p.cfg.CreatePipeline) > 0 {
		out := make([]pipeline.Job, 0, len(p.cfg.CreatePipeline))
		for _, j := range p.cfg.CreatePipeline {
			out = append(out, adaptJob(j))
		}
		return out
	}
	out := []pipeline.Job{
		&lazyCreateDatabase{Package: p},
		jobs.MigrateDatabase{
			Open:       p.openTenant,
			Migrations: p.cfg.TenantMigrations,
		},
	}
	if p.cfg.Database.PermissionControlled {
		out = append(out, &lazyApplyTenantDBCredentials{Package: p})
	}
	return out
}

func (p *Package) deleteJobs() []pipeline.Job {
	if len(p.cfg.DeletePipeline) > 0 {
		out := make([]pipeline.Job, 0, len(p.cfg.DeletePipeline))
		for _, j := range p.cfg.DeletePipeline {
			out = append(out, adaptJob(j))
		}
		return out
	}
	return []pipeline.Job{
		&lazyDeleteDatabase{Package: p},
	}
}

type jobAdapter struct{ Job }

func adaptJob(j Job) pipeline.Job { return jobAdapter{j} }

func (a jobAdapter) Name() string { return a.Job.Name() }
func (a jobAdapter) Handle(ctx context.Context, tenant models.Tenant) error {
	return a.Job.Handle(ctx, tenant)
}

type lazyCreateDatabase struct{ Package *Package }

func (*lazyCreateDatabase) Name() string { return "CreateDatabase" }

func (j *lazyCreateDatabase) Handle(ctx context.Context, tenant models.Tenant) error {
	manager, users, err := j.Package.managers(ctx)
	if err != nil {
		return err
	}
	return jobs.CreateDatabase{
		Manager: manager,
		Users:   users,
		NameFor: j.Package.tenantName,
		URLFor:  j.Package.adminTenantURL,
		Persist: func(ctx context.Context, tenant models.Tenant) error {
			_, err := model.Query[models.Tenant]().WhereEq("id", tenant.ID).Update(ctx, db.Values{
				"data": tenant.Data,
			})
			return err
		},
	}.Handle(ctx, tenant)
}

type lazyApplyTenantDBCredentials struct{ Package *Package }

func (*lazyApplyTenantDBCredentials) Name() string { return "ApplyTenantDatabaseCredentials" }

func (j *lazyApplyTenantDBCredentials) Handle(ctx context.Context, tenant models.Tenant) error {
	// Reload tenant data so we see credentials persisted by CreateDatabase.
	central := Central(ctx)
	fresh, err := model.Query[models.Tenant]().WhereEq("id", tenant.ID).First(central)
	if err != nil {
		return err
	}
	_, users, err := j.Package.managers(ctx)
	if err != nil {
		return err
	}
	return jobs.ApplyTenantDatabaseCredentials{
		Users: users,
		OpenAdmin: func(ctx context.Context, databaseURL string) (*db.DB, error) {
			return db.Open(db.Config{
				URL:            databaseURL,
				BasePath:       j.Package.basePath,
				MaxConnections: 1,
				Name:           "tenancy-admin-schema",
			}, j.Package.cfg.Drivers...)
		},
		Persist: func(ctx context.Context, tenant models.Tenant) error {
			_, err := model.Query[models.Tenant]().WhereEq("id", tenant.ID).Update(ctx, db.Values{
				"data": tenant.Data,
			})
			return err
		},
	}.Handle(ctx, fresh)
}

type lazyDeleteDatabase struct{ Package *Package }

func (*lazyDeleteDatabase) Name() string { return "DeleteDatabase" }

func (j *lazyDeleteDatabase) Handle(ctx context.Context, tenant models.Tenant) error {
	manager, users, err := j.Package.managers(ctx)
	if err != nil {
		return err
	}
	return jobs.DeleteDatabase{
		Manager: manager,
		Users:   users,
		NameFor: j.Package.tenantName,
		Close:   j.Package.pool.CloseTenant,
	}.Handle(ctx, tenant)
}

func (p *Package) manager(ctx context.Context) (database.Manager, error) {
	m, _, err := p.managers(ctx)
	return m, err
}

func (p *Package) managers(ctx context.Context) (database.Manager, database.UserManager, error) {
	central := db.From(Central(ctx))
	if p.cfg.Database.PermissionControlled {
		users, err := database.ManagerForPermissionControlled(central, p.template)
		if err != nil {
			return nil, nil, err
		}
		return users, users, nil
	}
	m, err := database.ManagerFor(central, p.template)
	return m, nil, err
}

// adminTenantURL builds the tenant database URL using the template credentials
// (admin), ignoring any stored tenancy_db_url that may already use a tenant role.
func (p *Package) adminTenantURL(tenant models.Tenant) (string, error) {
	name := tenant.DatabaseName()
	if name == "" {
		name = database.DefaultDatabaseName(p.cfg.Database.NamePrefix, tenant.ID)
	}
	return database.BuildURL(p.cfg.Database.TemplateURL, p.template, name)
}

func (p *Package) openTenant(_ context.Context, tenant models.Tenant) (*db.DB, error) {
	url, err := p.tenantURL(tenant)
	if err != nil {
		return nil, err
	}
	return p.pool.Get(tenant.ID, url)
}

// BelongsToTenant returns a fail-closed scoped query for single-DB mode.
func BelongsToTenant[T any](ctx context.Context, column string) (*model.Builder[T], error) {
	return database.Scoped[T](ctx, func(ctx context.Context) (string, bool) {
		t, ok := TenantFrom(ctx)
		return t.ID, ok
	}, column)
}

// Central returns a context bound to the central database when tenancy has
// preserved it; otherwise returns ctx unchanged.
func Central(ctx context.Context) context.Context {
	if c, ok := bootstrappers.CentralFrom(ctx); ok {
		return c.Context(ctx)
	}
	return ctx
}

// TenantCache returns the tenant-scoped cache from context.
func TenantCache(ctx context.Context) *cache.Cache {
	return bootstrappers.CacheFrom(ctx)
}

// StoragePath joins a relative key under the tenant filesystem prefix.
func StoragePath(ctx context.Context, key string) (string, error) {
	return bootstrappers.StoragePath(ctx, key)
}

// RootURL returns the tenant root URL override stored by bootstrappers.RootURL,
// or "" when that bootstrapper is not configured / not yet bootstrapped.
// go.laravel.com/urls has no context root override; use this helper (or
// Generator.WithRoot) when building absolute tenant links outside a request.
func RootURL(ctx context.Context) string {
	return bootstrappers.RootURLFrom(ctx)
}
