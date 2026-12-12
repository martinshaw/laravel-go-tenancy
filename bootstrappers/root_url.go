package bootstrappers

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"go.laravel.com/model"

	"github.com/martinshaw/laravel-go-tenancy/identification"
	"github.com/martinshaw/laravel-go-tenancy/models"
)

type rootURLKey struct{}
type priorRootURLKey struct{}

// HostResolver resolves the hostname used for a tenant's root URL.
type HostResolver func(ctx context.Context, tenant models.Tenant) (string, error)

// RootURL stores a tenant root URL override on context (scheme from AppURL,
// host from the tenant's domain). Opt-in: do not add to the default
// bootstrapper set. Use tenancy.RootURL(ctx) / RootURLFrom(ctx) to read it.
//
// go.laravel.com/urls generates from the request host or APP_URL and does not
// expose a context root override; prefer RootURLFrom when emitting absolute
// links from jobs or mail outside a tenant request host.
//
// Place RootURL before the Database bootstrapper, or ensure CentralFrom can
// resolve the central connection, so domain lookups hit the central database.
type RootURL struct {
	// AppURL is the application base URL (APP_URL) used for scheme and port.
	AppURL string
	// ResolveHost returns the tenant hostname. When nil, DefaultHostResolver
	// is used (SingleDomain + Domains table lookup).
	ResolveHost HostResolver
	// SingleDomain mirrors Identification.SingleDomainTenants for the default
	// host resolver.
	SingleDomain bool
	// Central returns a context bound to the central database for domain
	// lookups. When nil, Bootstrap uses CentralFrom(ctx) when available.
	Central func(ctx context.Context) context.Context
}

// Bootstrap resolves the tenant host and stores scheme://host as the root URL.
func (b RootURL) Bootstrap(ctx context.Context, tenant models.Tenant) (context.Context, error) {
	resolve := b.ResolveHost
	if resolve == nil {
		resolve = DefaultHostResolver(b.SingleDomain)
	}
	lookupCtx := ctx
	if b.Central != nil {
		lookupCtx = b.Central(ctx)
	} else if central, ok := CentralFrom(ctx); ok && central != nil {
		lookupCtx = central.Context(ctx)
	}
	host, err := resolve(lookupCtx, tenant)
	if err != nil {
		return ctx, err
	}
	host = identification.NormalizeHost(host)
	if host == "" {
		return ctx, fmt.Errorf("root url bootstrapper: empty tenant host")
	}
	root, err := JoinRootURL(b.AppURL, host)
	if err != nil {
		return ctx, err
	}
	prior, _ := ctx.Value(rootURLKey{}).(string)
	ctx = context.WithValue(ctx, priorRootURLKey{}, prior)
	return context.WithValue(ctx, rootURLKey{}, root), nil
}

// Revert restores the previous root URL override (usually empty).
func (RootURL) Revert(ctx context.Context) context.Context {
	prior, _ := ctx.Value(priorRootURLKey{}).(string)
	return context.WithValue(ctx, rootURLKey{}, prior)
}

// RootURLFrom returns the tenant root URL override, or "" when unset.
func RootURLFrom(ctx context.Context) string {
	s, _ := ctx.Value(rootURLKey{}).(string)
	return s
}

// DefaultHostResolver returns a HostResolver that uses tenant.Domain in
// single-domain mode, otherwise the first domains-table row for the tenant.
func DefaultHostResolver(singleDomain bool) HostResolver {
	return func(ctx context.Context, tenant models.Tenant) (string, error) {
		if singleDomain {
			if tenant.Domain != nil && strings.TrimSpace(*tenant.Domain) != "" {
				return *tenant.Domain, nil
			}
			return "", fmt.Errorf("root url: tenant %s has no domain", tenant.ID)
		}
		if tenant.Domain != nil && strings.TrimSpace(*tenant.Domain) != "" {
			return *tenant.Domain, nil
		}
		domain, err := model.Query[models.Domain]().WhereEq("tenant_id", tenant.ID).First(ctx)
		if err != nil {
			return "", fmt.Errorf("root url: resolve domain for tenant %s: %w", tenant.ID, err)
		}
		return domain.Domain, nil
	}
}

// JoinRootURL builds scheme://host using AppURL for scheme (and optional port)
// and host for the hostname.
func JoinRootURL(appURL, host string) (string, error) {
	host = identification.NormalizeHost(host)
	if host == "" {
		return "", fmt.Errorf("root url: empty host")
	}
	scheme := "http"
	port := ""
	if appURL != "" {
		u, err := url.Parse(appURL)
		if err != nil {
			return "", fmt.Errorf("root url: parse APP_URL: %w", err)
		}
		if u.Scheme != "" {
			scheme = strings.ToLower(u.Scheme)
		}
		if u.Port() != "" {
			port = u.Port()
		}
	}
	if port != "" {
		return scheme + "://" + host + ":" + port, nil
	}
	return scheme + "://" + host, nil
}
