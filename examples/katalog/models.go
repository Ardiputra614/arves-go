package main

import (
	"time"

	"github.com/Ardiputra614/arves-go/database"
)

// Category groups products.
type Category struct {
	database.Model
	Name     string    `db:"name" json:"name"`
	Slug     string    `db:"slug" json:"slug"`
	Products []Product `rel:"has_many" json:"-"`
}

// TableName keeps categories in "categories".
func (Category) TableName() string { return "categories" }

// Product is one item in the catalog.
type Product struct {
	database.Model
	database.SoftDeletes
	CategoryID  int64     `db:"category_id" json:"category_id"`
	SKU         string    `db:"sku" json:"sku"`
	Name        string    `db:"name" json:"name"`
	Slug        string    `db:"slug" json:"slug"`
	Price       int64     `db:"price" json:"price"`
	Stock       int64     `db:"stock" json:"stock"`
	Status      string    `db:"status" json:"status"`
	Description string    `db:"description" json:"description"`
	Category    *Category `rel:"belongs_to" json:"category,omitempty"`
}

// User can log in to the admin panel.
type User struct {
	database.Model
	Name            string     `db:"name"`
	Email           string     `db:"email"`
	Password        string     `db:"password"`
	EmailVerifiedAt *time.Time `db:"email_verified_at"`
}
