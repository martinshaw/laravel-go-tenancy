package jobs

import (
	"context"
	"testing"

	"github.com/martinshaw/laravel-go-tenancy/database"
	"github.com/martinshaw/laravel-go-tenancy/models"
)

type fakeManager struct {
	created []string
	deleted []string
}

func (f *fakeManager) CreateDatabase(_ context.Context, name string) error {
	f.created = append(f.created, name)
	return nil
}
func (f *fakeManager) DeleteDatabase(_ context.Context, name string) error {
	f.deleted = append(f.deleted, name)
	return nil
}
func (f *fakeManager) DatabaseExists(context.Context, string) (bool, error) { return false, nil }

type fakeUsers struct {
	fakeManager
	usersCreated []string
	usersDeleted []string
	lastPassword string
}

func (f *fakeUsers) CreateUser(_ context.Context, username, password, database string) error {
	f.usersCreated = append(f.usersCreated, username+"@"+database)
	f.lastPassword = password
	return nil
}
func (f *fakeUsers) PromoteUser(_ context.Context, username, database string) error {
	f.usersCreated = append(f.usersCreated, "promote:"+username+"@"+database)
	return nil
}
func (f *fakeUsers) DeleteUser(_ context.Context, username string) error {
	f.usersDeleted = append(f.usersDeleted, username)
	return nil
}

func TestCreateDatabaseWithoutUsers(t *testing.T) {
	m := &fakeManager{}
	var persisted models.Tenant
	tenant := models.Tenant{ID: "acme"}
	tenant.SetDatabaseName("tacme")
	err := CreateDatabase{
		Manager: m,
		URLFor: func(tenant models.Tenant) (string, error) {
			return "sqlite:tacme", nil
		},
		Persist: func(_ context.Context, tenant models.Tenant) error {
			persisted = tenant
			return nil
		},
	}.Handle(context.Background(), tenant)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.created) != 1 || m.created[0] != "tacme" {
		t.Fatalf("created = %#v", m.created)
	}
	if persisted.DatabaseURL() != "sqlite:tacme" {
		t.Fatalf("url = %q", persisted.DatabaseURL())
	}
	if _, ok := persisted.Data.V["tenancy_db_username"]; ok {
		t.Fatal("username should not be set without Users")
	}
}

func TestCreateDatabaseWithUsersStoresCredentialsKeepsAdminURL(t *testing.T) {
	users := &fakeUsers{}
	var persisted models.Tenant
	tenant := models.Tenant{ID: "acme"}
	tenant.SetDatabaseName("tacme")
	adminURL := "postgres://admin:secret@localhost:5432/tacme"
	err := CreateDatabase{
		Manager: users,
		Users:   users,
		URLFor: func(tenant models.Tenant) (string, error) {
			return adminURL, nil
		},
		Persist: func(_ context.Context, tenant models.Tenant) error {
			persisted = tenant
			return nil
		},
	}.Handle(context.Background(), tenant)
	if err != nil {
		t.Fatal(err)
	}
	if len(users.usersCreated) != 1 || users.usersCreated[0] != "tacme@tacme" {
		t.Fatalf("users = %#v", users.usersCreated)
	}
	if persisted.Data.V["tenancy_db_username"] != "tacme" {
		t.Fatalf("username = %#v", persisted.Data.V["tenancy_db_username"])
	}
	pass, _ := persisted.Data.V["tenancy_db_password"].(string)
	if pass == "" || pass != users.lastPassword {
		t.Fatalf("password not persisted")
	}
	if persisted.DatabaseURL() != adminURL {
		t.Fatalf("expected admin URL until ApplyTenantDatabaseCredentials, got %q", persisted.DatabaseURL())
	}
}

func TestApplyTenantDatabaseCredentialsPromotesAndRewritesURL(t *testing.T) {
	users := &fakeUsers{}
	tenant := models.Tenant{ID: "acme"}
	tenant.SetDatabaseName("tacme")
	tenant.Data.V["tenancy_db_url"] = "postgres://admin:secret@localhost:5432/tacme"
	tenant.Data.V["tenancy_db_username"] = "tacme"
	tenant.Data.V["tenancy_db_password"] = "s3cret"
	var persisted models.Tenant
	err := ApplyTenantDatabaseCredentials{
		Users: users,
		Persist: func(_ context.Context, tenant models.Tenant) error {
			persisted = tenant
			return nil
		},
	}.Handle(context.Background(), tenant)
	if err != nil {
		t.Fatal(err)
	}
	if len(users.usersCreated) != 1 || users.usersCreated[0] != "promote:tacme@tacme" {
		t.Fatalf("promote = %#v", users.usersCreated)
	}
	want, err := database.WithUserPassword("postgres://admin:secret@localhost:5432/tacme", "tacme", "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	if persisted.DatabaseURL() != want {
		t.Fatalf("url = %q want %q", persisted.DatabaseURL(), want)
	}
}

func TestDeleteDatabaseWithUsers(t *testing.T) {
	users := &fakeUsers{}
	tenant := models.Tenant{ID: "acme"}
	tenant.SetDatabaseName("tacme")
	tenant.Data.V["tenancy_db_username"] = "tacme"
	closed := false
	err := DeleteDatabase{
		Manager: users,
		Users:   users,
		Close: func(id string) error {
			closed = id == "acme"
			return nil
		},
	}.Handle(context.Background(), tenant)
	if err != nil {
		t.Fatal(err)
	}
	if !closed {
		t.Fatal("expected pool close")
	}
	if len(users.deleted) != 1 || users.deleted[0] != "tacme" {
		t.Fatalf("deleted db = %#v", users.deleted)
	}
	if len(users.usersDeleted) != 1 || users.usersDeleted[0] != "tacme" {
		t.Fatalf("deleted users = %#v", users.usersDeleted)
	}
}
