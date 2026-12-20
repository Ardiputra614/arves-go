package validate

import (
	"strings"
	"testing"
)

type signup struct {
	Name                 string `form:"name" validate:"required,max=5"`
	Email                string `form:"email" validate:"required,email"`
	Role                 string `form:"role" validate:"omitempty,in=admin|staff"`
	Age                  int    `form:"age" validate:"min=17"`
	Password             string `form:"password" validate:"required,min=8,confirmed"`
	PasswordConfirmation string `form:"password_confirmation"`
	Code                 string `form:"code" validate:"omitempty,alphanum,len=4"`
	Site                 string `form:"site" validate:"omitempty,url"`
}

func TestRules(t *testing.T) {
	ok := signup{Name: "Ardi", Email: "a@b.co", Age: 20, Password: "rahasia123", PasswordConfirmation: "rahasia123", Code: "AB12", Site: "https://x.id"}
	if err := Struct(ok, "en"); err != nil {
		t.Fatalf("valid input refused: %v", err)
	}
	bad := signup{Name: "Terlalu panjang", Email: "a@b", Role: "boss", Age: 10, Password: "short", PasswordConfirmation: "x", Code: "a!", Site: "javascript:x"}
	e := Struct(bad, "id").(Errors)
	for _, f := range []string{"name", "email", "role", "age", "password", "code", "site"} {
		if e.First(f) == "" {
			t.Errorf("%s should fail: %v", f, e)
		}
	}
	if !strings.Contains(e.First("name"), "maksimal 5") {
		t.Errorf("indonesian message: %q", e.First("name"))
	}
	if e := Struct(signup{}, "en").(Errors); e.First("name") != "is required" {
		t.Errorf("required: %v", e)
	}
}

func TestNumericRefusesNaNAndInfinity(t *testing.T) {
	type form struct {
		Price string `form:"price" validate:"numeric"`
	}
	for _, bad := range []string{"NaN", "nan", "Inf", "+Inf", "-Infinity", "1e999", "abc"} {
		if Struct(form{Price: bad}, "en") == nil {
			t.Errorf("%q accepted as a number", bad)
		}
	}
	for _, good := range []string{"0", "12.5", "-3", "1e3"} {
		if err := Struct(form{Price: good}, "en"); err != nil {
			t.Errorf("%q refused: %v", good, err)
		}
	}
}
