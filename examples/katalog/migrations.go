package main

import (
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/panel"
)

func init() {
	panel.RegisterMigrations()
	migrate.Register("2026_12_19_000001_create_katalog_tables",
		func(s *migrate.Schema) error {
			steps := []func() error{
				func() error {
					return s.Create("users", func(t *migrate.Table) {
						t.ID()
						t.String("name", 120)
						t.String("email", 191).Unique()
						t.String("password")
						t.DateTime("email_verified_at").Nullable()
						t.Timestamps()
					})
				},
				func() error {
					return s.Create("api_tokens", func(t *migrate.Table) {
						t.ID()
						t.ForeignID("user_id").Constrained().OnDelete("cascade")
						t.String("name")
						t.String("token_hash", 64).Unique()
						t.Text("scopes").Nullable()
						t.String("tenant", 64).Nullable()
						t.DateTime("last_used_at").Nullable()
						t.DateTime("expires_at").Nullable()
						t.Timestamps()
					})
				},
				func() error {
					return s.Create("categories", func(t *migrate.Table) {
						t.ID()
						t.String("name", 80)
						t.String("slug", 80).Unique()
						t.Timestamps()
					})
				},
				func() error {
					return s.Create("products", func(t *migrate.Table) {
						t.ID()
						t.ForeignID("category_id").Constrained().OnDelete("restrict")
						t.String("sku", 40)
						t.String("name", 160)
						t.String("slug", 180)
						t.BigInteger("price").Default(0)
						t.BigInteger("stock").Default(0)
						t.String("status", 20).Default("aktif")
						t.Text("description").Nullable()
						t.Timestamps()
						t.SoftDeletes()
						t.UniqueActive("sku")
						t.Index("status")
					})
				},
			}
			for _, step := range steps {
				if err := step(); err != nil {
					return err
				}
			}
			return nil
		},
		func(s *migrate.Schema) error {
			for _, t := range []string{"products", "categories", "api_tokens", "users"} {
				if err := s.Drop(t); err != nil {
					return err
				}
			}
			return nil
		})
}
