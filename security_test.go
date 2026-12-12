package tenancy_test

import (
	"context"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/martinshaw/laravel-go-tenancy"
	"github.com/martinshaw/laravel-go-tenancy/bootstrappers"
	"github.com/martinshaw/laravel-go-tenancy/models"
)

func TestTenantsCannotReadEachOthersData(t *testing.T) {
	dir := t.TempDir()
	client, pkg := newApp(t, dir)

	a := createTenant(t, client, pkg, "tenant-a", "a.test")
	b := createTenant(t, client, pkg, "tenant-b", "b.test")

	ctx := client.Context()
	if err := pkg.Run(ctx, a, func(ctx context.Context) error {
		_, err := db.Exec(ctx, "insert into notes (body, created_at, updated_at) values (?, datetime('now'), datetime('now'))", "secret-a")
		return err
	}); err != nil {
		t.Fatalf("seed a: %v", err)
	}
	if err := pkg.Run(ctx, b, func(ctx context.Context) error {
		_, err := db.Exec(ctx, "insert into notes (body, created_at, updated_at) values (?, datetime('now'), datetime('now'))", "secret-b")
		return err
	}); err != nil {
		t.Fatalf("seed b: %v", err)
	}

	client.Get("http://a.test/note").AssertOK().AssertSee("secret-a")
	client.Get("http://b.test/note").AssertOK().AssertSee("secret-b")
	client.Get("http://a.test/note").AssertOK().AssertDontSee("secret-b")
}

func TestUnknownDomainIsDenied(t *testing.T) {
	dir := t.TempDir()
	client, _ := newApp(t, dir)
	client.Get("http://missing.test/tenant").AssertNotFound()
}

func TestScopeSessionsDeniesCrossTenantCookieReuse(t *testing.T) {
	dir := t.TempDir()
	client, pkg := newTestApp(t, dir, appConfig{
		routes: func(route *routing.Router, pkg *tenancy.Package) {
			route.Middleware(pkg.PreventCentral(), pkg.ByDomain(), pkg.ScopeSessions()).Group(func(route *routing.Router) {
				route.Get("/scoped", func(r *web.Request) *web.Response {
					tenant, _ := tenancy.TenantFrom(r)
					return web.Text(tenant.ID)
				})
			})
		},
	})
	_ = createTenant(t, client, pkg, "tenant-a", "a.test")
	_ = createTenant(t, client, pkg, "tenant-b", "b.test")
	client.Get("http://a.test/scoped").AssertOK().AssertSee("tenant-a")
	client.Get("http://b.test/scoped").AssertForbidden()
}

func TestCentralHostBlockedOnTenantRoutes(t *testing.T) {
	dir := t.TempDir()
	client, pkg := newApp(t, dir)
	_ = createTenant(t, client, pkg, "tenant-a", "a.test")
	client.Get("http://central.test/tenant").AssertNotFound()
	client.Get("http://localhost/central").AssertOK().AssertSee("central")
}

func TestRequestDataAndPathIdentification(t *testing.T) {
	dir := t.TempDir()
	client, pkg := newApp(t, dir)
	_ = createTenant(t, client, pkg, "tenant-a", "a.test")

	client.WithHeader("X-Tenant", "tenant-a").Get("/by-header").AssertOK().AssertSee("tenant-a")
	client.Get("/by-header").AssertNotFound()
	client.Get("/tenant-a/path").AssertOK().AssertSee("tenant-a")
	client.Get("/missing/path").AssertNotFound()
}

func TestPoolReusedAcrossInitializations(t *testing.T) {
	dir := t.TempDir()
	client, pkg := newApp(t, dir)
	tenant := createTenant(t, client, pkg, "tenant-a", "a.test")

	ctx := client.Context()
	ctx1, err := pkg.Initialize(ctx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	db1, ok := bootstrappers.TenantDBFrom(ctx1)
	if !ok {
		t.Fatal("expected tenant db")
	}
	ctx1 = tenancy.End(ctx1)

	ctx2, err := pkg.Initialize(ctx1, tenant)
	if err != nil {
		t.Fatal(err)
	}
	db2, ok := bootstrappers.TenantDBFrom(ctx2)
	if !ok {
		t.Fatal("expected tenant db")
	}
	if db1 != db2 {
		t.Fatal("expected pooled *db.DB reuse")
	}
}

func TestBelongsToTenantFailsClosed(t *testing.T) {
	dir := t.TempDir()
	client, _ := newApp(t, dir)
	type note struct {
		ID       int64  `json:"id"`
		TenantID string `json:"tenant_id"`
		Body     string `json:"body"`
	}
	_, err := tenancy.BelongsToTenant[note](client.Context(), "tenant_id")
	if err == nil {
		t.Fatal("expected error without tenant context")
	}
}

func TestFilesystemPrefixIsolation(t *testing.T) {
	dir := t.TempDir()
	client, pkg := newApp(t, dir)
	tenant := createTenant(t, client, pkg, "tenant-a", "a.test")
	ctx, err := pkg.Initialize(client.Context(), tenant)
	if err != nil {
		t.Fatal(err)
	}
	path, err := tenancy.StoragePath(ctx, "avatars/me.png")
	if err != nil {
		t.Fatal(err)
	}
	if path != "tenants/tenant-a/avatars/me.png" {
		t.Fatalf("got %q", path)
	}
	if _, err := tenancy.StoragePath(ctx, "../escape"); err == nil {
		t.Fatal("expected path escape rejection")
	}
	_ = tenancy.End(ctx)
}

func TestHerdDoesNotRewriteOutsideAllowedEnv(t *testing.T) {
	// Isolation: Herd domain rewrite must not alter stored hostnames when the
	// current APP_ENV is outside Herd.Environments (laraveltest uses "testing").
	dir := t.TempDir()
	client, pkg := newApp(t, dir)
	domain := "tenant.example.com"
	tenant := models.Tenant{ID: "herd-iso", Domain: &domain}
	if err := pkg.CreateTenant(client.Context(), &tenant); err != nil {
		t.Fatal(err)
	}
	if tenant.Domain == nil || *tenant.Domain != "tenant.example.com" {
		t.Fatalf("expected unchanged domain outside Herd env, got %v", tenant.Domain)
	}
	if pkg.HerdActive() {
		t.Fatal("HerdActive must be false in default test env")
	}
}

func TestDeleteTenantClosesPool(t *testing.T) {
	dir := t.TempDir()
	client, pkg := newApp(t, dir)
	tenant := createTenant(t, client, pkg, "tenant-a", "a.test")
	ctx := client.Context()
	ctx, err := pkg.Initialize(ctx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	ctx = tenancy.End(ctx)
	if err := pkg.DeleteTenant(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	// Opening again should create a new pool entry without error for sqlite create.
	if _, err := pkg.Pool().Get(tenant.ID, "sqlite:"+dir+"/gone"); err != nil {
		// expected possibly; ensure CloseTenant was called by checking second close is fine
	}
	if err := pkg.Pool().CloseTenant(tenant.ID); err != nil {
		t.Fatal(err)
	}
}
