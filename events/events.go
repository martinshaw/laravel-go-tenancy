package events

import "github.com/martinshaw/laravel-go-tenancy/models"

// TenantCreated is dispatched after a tenant record is created and (optionally)
// provisioned.
type TenantCreated struct {
	Tenant models.Tenant
}

// TenantDeleted is dispatched after a tenant is torn down and deleted.
type TenantDeleted struct {
	Tenant models.Tenant
}

// TenancyInitialized is dispatched after bootstrappers complete.
type TenancyInitialized struct {
	Tenant models.Tenant
}

// TenancyEnded is dispatched after tenancy is reverted.
type TenancyEnded struct {
	TenantID string
}

// DomainCreated is dispatched after a domains-table row is inserted.
type DomainCreated struct {
	Domain models.Domain
}

// DomainDeleted is dispatched after a domains-table row is removed.
type DomainDeleted struct {
	Domain models.Domain
}

// DomainUpdated is dispatched after UpdateDomain rewrites a hostname.
type DomainUpdated struct {
	OldDomain models.Domain
	NewDomain models.Domain
}
