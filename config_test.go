package tenancy_test

import (
	"path/filepath"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"

	"github.com/martinshaw/laravel-go-tenancy"
	"github.com/martinshaw/laravel-go-tenancy/identification"
)

func TestConfigRejectsInvalidEarlyStrategy(t *testing.T) {
	dir := t.TempDir()
	pkg := tenancy.New(func(cfg *tenancy.Config) {
		cfg.Drivers = []db.Driver{sqlite.Driver}
		cfg.Database.TemplateURL = "sqlite:" + filepath.Join(dir, "{database}")
		cfg.Identification.EarlyIdentification = true
		cfg.Identification.EarlyStrategy = identification.Strategy("nope")
	})
	_, err := laravel.New(laravel.Options{
		Drivers:  []db.Driver{sqlite.Driver},
		Packages: []laravel.Package{pkg},
		Config:   laraveltest.Config(),
		Env: config.NewEnv(map[string]string{
			"DATABASE_URL": "sqlite:" + filepath.Join(dir, "central.sqlite"),
			"APP_KEY":      "base64:jp0V5pahjFoJhAXjJ+2zBPThiMr7CUoFEAqtAloj7fA=",
		}),
	})
	if err == nil {
		t.Fatal("expected validation error")
	}
	if !strings.Contains(err.Error(), "EarlyStrategy") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestConfigEnvOverridesWhenCodeLeavesDefaults(t *testing.T) {
	dir := t.TempDir()
	// Code sets only required fields; Identification/CentralDomains come from env
	// (env is applied before configure, so configure must not overwrite them).
	pkg := tenancy.New(func(cfg *tenancy.Config) {
		cfg.Drivers = []db.Driver{sqlite.Driver}
		cfg.Database.TemplateURL = "sqlite:" + filepath.Join(dir, "{database}")
		cfg.Database.NamePrefix = "t"
		cfg.TenantMigrations = tenantMigrations()
		cfg.Identification.SingleDomainTenants = true
		// Leave CentralDomains and early-identification fields alone so env wins.
	})

	client := laraveltest.New(t, laravel.Options{
		Drivers:  []db.Driver{sqlite.Driver},
		Packages: []laravel.Package{pkg},
		Config:   laraveltest.Config(),
	}, laraveltest.Env(map[string]string{
		"DATABASE_URL":                "sqlite:" + filepath.Join(dir, "central.sqlite"),
		"TENANCY_CENTRAL_DOMAINS":      "app.test,admin.test",
		"TENANCY_EARLY_IDENTIFICATION": "true",
		"TENANCY_EARLY_STRATEGY":       "path",
		"TENANCY_DEFAULT_ROUTE_MODE":   "universal",
		"TENANCY_HEADER":              "X-Org",
	}), laraveltest.RefreshDatabase)

	cfg := pkg.Config()
	if len(cfg.CentralDomains) != 2 || cfg.CentralDomains[0] != "app.test" {
		t.Fatalf("central domains = %#v", cfg.CentralDomains)
	}
	if !cfg.Identification.EarlyIdentification {
		t.Fatal("expected early identification from env")
	}
	if cfg.Identification.EarlyStrategy != identification.StrategyPath {
		t.Fatalf("strategy = %q", cfg.Identification.EarlyStrategy)
	}
	if cfg.Identification.DefaultRouteMode != identification.ModeUniversal {
		t.Fatalf("mode = %q", cfg.Identification.DefaultRouteMode)
	}
	if cfg.Identification.Header != "X-Org" {
		t.Fatalf("header = %q", cfg.Identification.Header)
	}
	_ = client
}

func TestConfigCodeOverridesEnv(t *testing.T) {
	dir := t.TempDir()
	client, pkg := newTestApp(t, dir, appConfig{
		configure: func(cfg *tenancy.Config) {
			cfg.CentralDomains = []string{"from-code.test"}
			cfg.Identification.Header = "X-From-Code"
		},
		env: map[string]string{
			"TENANCY_CENTRAL_DOMAINS": "from-env.test",
			"TENANCY_HEADER":         "X-From-Env",
		},
	})
	cfg := pkg.Config()
	if len(cfg.CentralDomains) != 1 || cfg.CentralDomains[0] != "from-code.test" {
		t.Fatalf("code should win: %#v", cfg.CentralDomains)
	}
	if cfg.Identification.Header != "X-From-Code" {
		t.Fatalf("code should win header: %q", cfg.Identification.Header)
	}
	_ = client
}

func TestConfigPermissionControlledFromEnv(t *testing.T) {
	dir := t.TempDir()
	client, pkg := newTestApp(t, dir, appConfig{
		env: map[string]string{
			"TENANCY_DATABASE_PERMISSION_CONTROLLED": "true",
		},
	})
	if !pkg.Config().Database.PermissionControlled {
		t.Fatal("expected PermissionControlled from env")
	}
	_ = client
}

func TestConfigPermissionControlledDefaultsOff(t *testing.T) {
	dir := t.TempDir()
	client, pkg := newApp(t, dir)
	if pkg.Config().Database.PermissionControlled {
		t.Fatal("PermissionControlled must default false")
	}
	_ = client
}
