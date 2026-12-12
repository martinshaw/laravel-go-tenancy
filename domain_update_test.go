package tenancy_test

import (
	"testing"

	"go.laravel.com/eventtest"
	"go.laravel.com/model"

	"github.com/martinshaw/laravel-go-tenancy"
	"github.com/martinshaw/laravel-go-tenancy/bootstrappers"
	"github.com/martinshaw/laravel-go-tenancy/events"
	"github.com/martinshaw/laravel-go-tenancy/models"
)

func TestUpdateDomainRewritesRowAndDispatchesEvent(t *testing.T) {
	dir := t.TempDir()
	client, pkg := newTestApp(t, dir, appConfig{
		configure: func(cfg *tenancy.Config) {
			cfg.Identification.SingleDomainTenants = false
			cfg.Herd.Enabled = false
		},
	})
	dispatched := eventtest.New(client)

	tenant := createTenant(t, client, pkg, "acme", "")
	if _, err := pkg.CreateDomain(client.Context(), tenant.ID, "old.acme.test"); err != nil {
		t.Fatal(err)
	}

	stored, err := pkg.UpdateDomain(client.Context(), "old.acme.test", "new.acme.test")
	if err != nil {
		t.Fatal(err)
	}
	if stored != "new.acme.test" {
		t.Fatalf("stored = %q", stored)
	}

	existsOld, err := model.Query[models.Domain]().WhereEq("domain", "old.acme.test").Exists(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if existsOld {
		t.Fatal("old domain row should be gone")
	}
	existsNew, err := model.Query[models.Domain]().WhereEq("domain", "new.acme.test").Exists(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !existsNew {
		t.Fatal("new domain row missing")
	}

	dispatched.AssertDispatched(func(e events.DomainUpdated) bool {
		return e.OldDomain.Domain == "old.acme.test" &&
			e.NewDomain.Domain == "new.acme.test" &&
			e.NewDomain.TenantID == "acme"
	})
}

func TestUpdateDomainWithHerdInactiveStillUpdates(t *testing.T) {
	dir := t.TempDir()
	client, pkg := newTestApp(t, dir, appConfig{
		configure: func(cfg *tenancy.Config) {
			cfg.Identification.SingleDomainTenants = false
			cfg.Herd.Enabled = false
		},
	})
	tenant := createTenant(t, client, pkg, "acme", "")
	if _, err := pkg.CreateDomain(client.Context(), tenant.ID, "a.acme.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := pkg.UpdateDomain(client.Context(), "a.acme.test", "b.acme.test"); err != nil {
		t.Fatal(err)
	}
	d, err := model.Query[models.Domain]().WhereEq("domain", "b.acme.test").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if d.TenantID != "acme" {
		t.Fatalf("tenant = %q", d.TenantID)
	}
}

func TestUpdateDomainRejectsCentralHost(t *testing.T) {
	dir := t.TempDir()
	client, pkg := newTestApp(t, dir, appConfig{
		configure: func(cfg *tenancy.Config) {
			cfg.Identification.SingleDomainTenants = false
		},
	})
	tenant := createTenant(t, client, pkg, "acme", "")
	if _, err := pkg.CreateDomain(client.Context(), tenant.ID, "acme.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := pkg.UpdateDomain(client.Context(), "acme.test", "central.test"); err == nil {
		t.Fatal("expected rejection of central domain")
	}
}

func TestUpdateDomainHerdUnlinkAndLink(t *testing.T) {
	dir := t.TempDir()
	fake := &recordingHerd{path: "/bin/herd", which: "Driver"}
	client, pkg := newTestApp(t, dir, appConfig{
		configure: func(cfg *tenancy.Config) {
			cfg.Identification.SingleDomainTenants = false
			cfg.Herd.Runner = fake
			cfg.Herd.Environments = []string{"testing"}
		},
	})
	tenant := createTenant(t, client, pkg, "acme", "")
	stored, err := pkg.CreateDomain(client.Context(), tenant.ID, "old.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if stored != "old.example.com.test" {
		t.Fatalf("stored = %q", stored)
	}
	updated, err := pkg.UpdateDomain(client.Context(), "old.example.com", "new.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if updated != "new.example.com.test" {
		t.Fatalf("updated = %q", updated)
	}
	if got := fake.lastOp("unlink"); got != "old.example.com" {
		t.Fatalf("expected unlink old.example.com, got %q (ops=%v)", got, fake.ops())
	}
	if got := fake.lastOp("link"); got != "new.example.com" {
		t.Fatalf("expected link new.example.com, got %q (ops=%v)", got, fake.ops())
	}
}

func TestRootURLHelperWithOptInBootstrapper(t *testing.T) {
	dir := t.TempDir()
	client, pkg := newTestApp(t, dir, appConfig{
		configure: func(cfg *tenancy.Config) {
			cfg.Bootstrappers = []tenancy.Bootstrapper{
				bootstrappers.RootURL{AppURL: "https://central.example.com"},
				&bootstrappers.Database{},
				bootstrappers.Cache{},
				bootstrappers.Filesystem{},
				bootstrappers.Queue{},
				bootstrappers.Session{},
			}
		},
	})
	tenant := createTenant(t, client, pkg, "acme", "acme.test")
	ctx, err := pkg.Initialize(client.Context(), tenant)
	if err != nil {
		t.Fatal(err)
	}
	if got := tenancy.RootURL(ctx); got != "https://acme.test" {
		t.Fatalf("RootURL = %q", got)
	}
	ctx = tenancy.End(ctx)
	if tenancy.RootURL(ctx) != "" {
		t.Fatal("expected empty RootURL after End")
	}
}
