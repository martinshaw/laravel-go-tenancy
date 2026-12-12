package identification

import (
	"context"
	"net/http"

	"go.laravel.com/web"

	"github.com/martinshaw/laravel-go-tenancy/models"
)

// DefaultSessionTenantKey is the session key used by ScopeSessions.
const DefaultSessionTenantKey = "tenancy_tenant_id"

// ScopeSessions binds the HTTP session to the current tenant id. On first
// visit it stores the tenant id under Key (default tenancy_tenant_id). If the
// session already holds a different tenant id, the request is denied (403).
//
// Opt-in per route group; not applied globally. Requires StartSession (or
// another middleware that attaches a session) to run first. Use when tenant
// routes share a cookie domain and you want to prevent accidental cross-tenant
// session reuse.
type ScopeSessions struct {
	// Key is the session key for the tenant id (default tenancy_tenant_id).
	Key string
	// TenantFrom returns the initialized tenant. When nil, denies (fail-closed).
	// *web.Request implements context.Context, so tenancy.TenantFrom works.
	TenantFrom func(ctx context.Context) (models.Tenant, bool)
	// Fail handles mismatch / missing tenant. Default is HTTP 403.
	Fail OnFail
}

func (m ScopeSessions) key() string {
	if m.Key != "" {
		return m.Key
	}
	return DefaultSessionTenantKey
}

func (m ScopeSessions) fail(r *web.Request) *web.Response {
	if m.Fail != nil {
		return m.Fail(r)
	}
	return web.Abort(http.StatusForbidden)
}

// Handle scopes the session to the current tenant or denies on mismatch.
func (m ScopeSessions) Handle(r *web.Request, next web.Next) *web.Response {
	if m.TenantFrom == nil {
		return m.fail(r)
	}
	tenant, ok := m.TenantFrom(r)
	if !ok || tenant.ID == "" {
		return m.fail(r)
	}
	if !r.HasSession() {
		return m.fail(r)
	}
	key := m.key()
	sess := r.Session()
	if stored, ok := sess.Value[string](key); ok && stored != "" {
		if stored != tenant.ID {
			return m.fail(r)
		}
		return next(r)
	}
	sess.Put(key, tenant.ID)
	return next(r)
}
