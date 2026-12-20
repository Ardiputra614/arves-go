package storage

import (
	"context"
	"errors"
	"io"

	"github.com/Ardiputra614/arves-go/tenant"
)

// ErrNoTenant means a tenant disk was made from a context without a tenant.
var ErrNoTenant = errors.New("storage: this disk is per tenant, but the context has no tenant")

// ForTenant returns a view of d that keeps the files of the context's tenant
// under tenants/<id>/. Names are checked first (no "..", no NUL), so a name
// from one tenant can never reach another tenant's folder. Without a tenant
// in ctx every operation fails with ErrNoTenant.
//
//	disk := storage.ForTenant(c.Context(), app.Disk)
//	disk.Put("invoices/42.pdf", file) // tenants/acme/invoices/42.pdf
func ForTenant(ctx context.Context, d Disk) Disk {
	id, ok := tenant.ID(ctx)
	if !ok {
		return tenantDisk{d: d}
	}
	return tenantDisk{d: d, prefix: "tenants/" + id + "/"}
}

type tenantDisk struct {
	d      Disk
	prefix string
}

func (t tenantDisk) name(name string) (string, error) {
	if t.prefix == "" {
		return "", ErrNoTenant
	}
	clean, err := rel(name)
	if err != nil {
		return "", err
	}
	return t.prefix + clean, nil
}

func (t tenantDisk) Put(name string, r io.Reader) error {
	n, err := t.name(name)
	if err != nil {
		return err
	}
	return t.d.Put(n, r)
}

func (t tenantDisk) Open(name string) (io.ReadCloser, error) {
	n, err := t.name(name)
	if err != nil {
		return nil, err
	}
	return t.d.Open(n)
}

func (t tenantDisk) Delete(name string) error {
	n, err := t.name(name)
	if err != nil {
		return err
	}
	return t.d.Delete(n)
}

func (t tenantDisk) Exists(name string) bool {
	n, err := t.name(name)
	return err == nil && t.d.Exists(n)
}

// URL is "" for a name that is not allowed or without a tenant. A public
// URL can be opened by anyone who has it; serve tenant files that must stay
// private through a handler that checks the tenant, or a signed link.
func (t tenantDisk) URL(name string) string {
	n, err := t.name(name)
	if err != nil {
		return ""
	}
	return t.d.URL(n)
}
