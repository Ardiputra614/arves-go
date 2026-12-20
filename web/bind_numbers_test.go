package web

import (
	"net/url"
	"testing"
)

func TestBindRefusesOverflowAndNaN(t *testing.T) {
	type form struct {
		Age   int8    `form:"age"`
		Qty   uint8   `form:"qty"`
		Price float64 `form:"price"`
		Rate  float32 `form:"rate"`
	}
	bad := []url.Values{
		{"age": {"300"}},
		{"qty": {"256"}},
		{"price": {"NaN"}},
		{"price": {"Inf"}},
		{"rate": {"1e300"}},
	}
	for _, v := range bad {
		var f form
		if err := bindValues(v, &f); err == nil {
			t.Errorf("%v accepted: %+v", v, f)
		}
	}
	var f form
	if err := bindValues(url.Values{"age": {"30"}, "qty": {"200"}, "price": {"12,5"}, "rate": {"0.5"}}, &f); err != nil || f.Age != 30 || f.Qty != 200 || f.Price != 12.5 || f.Rate != 0.5 {
		t.Fatalf("valid values: %+v %v", f, err)
	}
}
