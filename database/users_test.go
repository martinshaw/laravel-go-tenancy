package database

import (
	"strings"
	"testing"
)

func TestWithUserPassword(t *testing.T) {
	got, err := WithUserPassword("postgres://admin:secret@localhost:5432/tenant_acme", "tenant_acme", "p@ss:word")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "tenant_acme") {
		t.Fatalf("expected username in URL, got %q", got)
	}
	if !strings.Contains(got, "localhost:5432/tenant_acme") {
		t.Fatalf("expected host/db preserved, got %q", got)
	}
	if strings.Contains(got, "admin:") {
		t.Fatalf("admin user should be replaced, got %q", got)
	}

	if _, err := WithUserPassword("", "u", "p"); err == nil {
		t.Fatal("expected error for empty URL")
	}
	if _, err := WithUserPassword("postgres://localhost/db", "", "p"); err == nil {
		t.Fatal("expected error for empty user")
	}
}

func TestRandomPassword(t *testing.T) {
	a, err := RandomPassword()
	if err != nil {
		t.Fatal(err)
	}
	b, err := RandomPassword()
	if err != nil {
		t.Fatal(err)
	}
	if a == "" || b == "" {
		t.Fatal("expected non-empty passwords")
	}
	if a == b {
		t.Fatal("expected distinct passwords")
	}
}

func TestDefaultUsername(t *testing.T) {
	if got := DefaultUsername("tenantacme"); got != "tenantacme" {
		t.Fatalf("got %q", got)
	}
}

func TestQuotePGLiteral(t *testing.T) {
	if got := quotePGLiteral(`o'reilly`); got != `'o''reilly'` {
		t.Fatalf("got %q", got)
	}
}

func TestManagerForPermissionControlledRejectsSQLite(t *testing.T) {
	_, err := ManagerForPermissionControlled(nil, "sqlite:central")
	if err == nil {
		t.Fatal("expected error for sqlite")
	}
	if !strings.Contains(err.Error(), "PostgreSQL") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestManagerForPermissionControlledPostgres(t *testing.T) {
	m, err := ManagerForPermissionControlled(nil, "postgres://u:p@localhost/central")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.(PermissionControlledPostgresManager); !ok {
		t.Fatalf("got %T", m)
	}
}
