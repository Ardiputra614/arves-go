package storage

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/Ardiputra614/arves-go/tenant"
)

func TestTenantDiskKeepsTenantsApart(t *testing.T) {
	base := Local{Root: t.TempDir(), BaseURL: "/files"}
	a := ForTenant(tenant.With(context.Background(), "acme"), base)
	b := ForTenant(tenant.With(context.Background(), "beta"), base)
	if err := a.Put("invoices/1.pdf", strings.NewReader("rahasia A")); err != nil {
		t.Fatal(err)
	}
	if b.Exists("invoices/1.pdf") {
		t.Fatal("tenant beta sees tenant acme's file")
	}
	for _, name := range []string{"../acme/invoices/1.pdf", "../../tenants/acme/invoices/1.pdf", "x/../../acme/invoices/1.pdf", "a\x00b"} {
		if _, err := b.Open(name); !errors.Is(err, ErrBadName) {
			t.Errorf("%q: %v, want ErrBadName", name, err)
		}
		if err := b.Delete(name); !errors.Is(err, ErrBadName) {
			t.Errorf("delete %q: %v", name, err)
		}
	}
	f, err := a.Open("/invoices/1.pdf")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(f)
	f.Close()
	if string(got) != "rahasia A" {
		t.Fatalf("read %q", got)
	}
	if !base.Exists("tenants/acme/invoices/1.pdf") {
		t.Fatal("file is not under tenants/acme/")
	}
	if u := a.URL("invoices/1.pdf"); u != "/files/tenants/acme/invoices/1.pdf" {
		t.Fatalf("url %q", u)
	}

	none := ForTenant(context.Background(), base)
	if err := none.Put("x.txt", strings.NewReader("x")); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("no tenant: %v", err)
	}
	if none.Exists("x.txt") || none.URL("x.txt") != "" {
		t.Fatal("a disk without tenant must not reach any file")
	}
}
