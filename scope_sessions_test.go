package tenancy_test

import (
	"testing"

	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/martinshaw/laravel-go-tenancy"
)

func TestScopeSessionsSetsAndEnforcesTenant(t *testing.T) {
	dir := t.TempDir()
	client, pkg := newTestApp(t, dir, appConfig{
		routes: func(route *routing.Router, pkg *tenancy.Package) {
			route.Middleware(pkg.PreventCentral(), pkg.ByDomain(), pkg.ScopeSessions()).Group(func(route *routing.Router) {
				route.Get("/scoped", func(r *web.Request) *web.Response {
					tenant, _ := tenancy.TenantFrom(r)
					stored, _ := r.Session().Value[string]("tenancy_tenant_id")
					return web.Text(tenant.ID + ":" + stored)
				})
			})
		},
	})
	_ = createTenant(t, client, pkg, "acme", "acme.test")
	_ = createTenant(t, client, pkg, "beta", "beta.test")

	first := client.Get("http://acme.test/scoped")
	first.AssertOK().AssertSee("acme:acme")

	// Same client/cookie jar visiting another tenant must be denied.
	client.Get("http://beta.test/scoped").AssertForbidden()
}

func TestScopeSessionsAllowsSameTenant(t *testing.T) {
	dir := t.TempDir()
	client, pkg := newTestApp(t, dir, appConfig{
		routes: func(route *routing.Router, pkg *tenancy.Package) {
			route.Middleware(pkg.PreventCentral(), pkg.ByDomain(), pkg.ScopeSessions()).Group(func(route *routing.Router) {
				route.Get("/scoped", func(r *web.Request) *web.Response {
					return web.Text("ok")
				})
			})
		},
	})
	_ = createTenant(t, client, pkg, "acme", "acme.test")
	client.Get("http://acme.test/scoped").AssertOK().AssertSee("ok")
	client.Get("http://acme.test/scoped").AssertOK().AssertSee("ok")
}
