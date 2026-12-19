package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/seed"
)

var sampleCategories = []string{"Kopi", "Teh", "Roti", "Camilan"}

var sampleProducts = map[string][]string{
	"Kopi":    {"Kopi Susu Gula Aren", "Americano", "Cappuccino", "Kopi Tubruk", "Es Kopi Pandan"},
	"Teh":     {"Es Teh Lemon", "Teh Tarik", "Matcha Latte", "Teh Melati"},
	"Roti":    {"Roti Bakar Cokelat", "Croissant Mentega", "Roti Sobek Keju", "Donat Gula"},
	"Camilan": {"Pisang Goreng Keju", "Tahu Crispy", "Kentang Goreng", "Cireng Rujak"},
}

func init() {
	seed.Register("katalog", func(ctx context.Context, db *database.DB) error {
		pass := os.Getenv("KATALOG_ADMIN_PASSWORD")
		if pass == "" {
			pass = "rahasia123"
			fmt.Println("seed: admin password is the demo one; set KATALOG_ADMIN_PASSWORD before deploying")
		}
		hash, err := auth.Hash(pass)
		if err != nil {
			return err
		}
		admin := User{Name: "Admin", Email: "admin@katalog.test", Password: hash}
		if err := database.For[User](db).Create(ctx, &admin); err != nil {
			return err
		}
		var cats []Category
		for _, n := range sampleCategories {
			cats = append(cats, Category{Name: n, Slug: slugify(n)})
		}
		if _, err := database.For[Category](db).CreateMany(ctx, cats); err != nil {
			return err
		}
		saved, err := database.For[Category](db).OrderBy("id").Get(ctx)
		if err != nil {
			return err
		}
		var products []Product
		i := 0
		for _, c := range saved {
			for _, name := range sampleProducts[c.Name] {
				i++
				products = append(products, Product{
					CategoryID: c.ID, SKU: fmt.Sprintf("KAT-%03d", i), Name: name, Slug: slugify(name),
					Price: int64(12000 + (i%7)*3000), Stock: int64((i * 7) % 40), Status: "aktif",
					Description: name + " buatan sendiri, dibuat segar setiap hari.",
				})
			}
		}
		_, err = database.For[Product](db).CreateMany(ctx, products)
		return err
	})
}

func slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}
