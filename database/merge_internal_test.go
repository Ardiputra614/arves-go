package database

import "testing"

func TestMergeSQL(t *testing.T) {
	d, _ := DialectFor("sqlserver")
	cols := []column{{name: "sku"}, {name: "name"}, {name: "price"}}
	got := mergeSQL(d, "products", cols, []string{"(?, ?, ?)", "(?, ?, ?)"}, []string{"sku"}, []string{"name", "price"}, true)
	want := "MERGE INTO [products] WITH (HOLDLOCK) AS t USING (VALUES (?, ?, ?), (?, ?, ?)) AS s ([sku], [name], [price])" +
		" ON t.[sku] = s.[sku] AND t.[deleted_at] IS NULL" +
		" WHEN MATCHED THEN UPDATE SET t.[name] = s.[name], t.[price] = s.[price]" +
		" WHEN NOT MATCHED THEN INSERT ([sku], [name], [price]) VALUES (s.[sku], s.[name], s.[price]);"
	if got != want {
		t.Fatalf("\n got %s\nwant %s", got, want)
	}
	keep := mergeSQL(d, "products", cols[:1], []string{"(?)"}, []string{"sku"}, nil, false)
	if keep != "MERGE INTO [products] WITH (HOLDLOCK) AS t USING (VALUES (?)) AS s ([sku]) ON t.[sku] = s.[sku] WHEN NOT MATCHED THEN INSERT ([sku]) VALUES (s.[sku]);" {
		t.Fatalf("insert only: %s", keep)
	}
	if r := rebind(d, "VALUES (?, ?)"); r != "VALUES (@p1, @p2)" {
		t.Fatalf("rebind: %s", r)
	}
}
