package bootstrappers_test

import (
	"context"
	"testing"

	"github.com/martinshaw/laravel-go-tenancy/bootstrappers"
	"github.com/martinshaw/laravel-go-tenancy/models"
)

func TestJoinRootURL(t *testing.T) {
	got, err := bootstrappers.JoinRootURL("https://app.example.com", "acme.test")
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://acme.test" {
		t.Fatalf("got %q", got)
	}

	got, err = bootstrappers.JoinRootURL("http://localhost:8080", "acme.test")
	if err != nil {
		t.Fatal(err)
	}
	if got != "http://acme.test:8080" {
		t.Fatalf("got %q", got)
	}

	got, err = bootstrappers.JoinRootURL("", "Acme.TEST")
	if err != nil {
		t.Fatal(err)
	}
	if got != "http://acme.test" {
		t.Fatalf("got %q", got)
	}
}

func TestRootURLBootstrapperSingleDomain(t *testing.T) {
	domain := "acme.example.com"
	tenant := models.Tenant{ID: "acme", Domain: &domain}
	b := bootstrappers.RootURL{
		AppURL:       "https://central.example.com",
		SingleDomain: true,
	}
	ctx, err := b.Bootstrap(context.Background(), tenant)
	if err != nil {
		t.Fatal(err)
	}
	if got := bootstrappers.RootURLFrom(ctx); got != "https://acme.example.com" {
		t.Fatalf("got %q", got)
	}
	ctx = b.Revert(ctx)
	if bootstrappers.RootURLFrom(ctx) != "" {
		t.Fatal("expected cleared root URL after Revert")
	}
}

func TestRootURLBootstrapperCustomResolver(t *testing.T) {
	b := bootstrappers.RootURL{
		AppURL: "https://app.test",
		ResolveHost: func(ctx context.Context, tenant models.Tenant) (string, error) {
			return "custom." + tenant.ID + ".test", nil
		},
	}
	ctx, err := b.Bootstrap(context.Background(), models.Tenant{ID: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	if got := bootstrappers.RootURLFrom(ctx); got != "https://custom.acme.test" {
		t.Fatalf("got %q", got)
	}
}
