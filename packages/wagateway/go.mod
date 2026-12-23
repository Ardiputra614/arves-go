module github.com/Ardiputra614/arves-go/packages/wagateway

go 1.26.0

require github.com/Ardiputra614/arves-go v0.0.0-20261219022255-46dd7c4f7813

require (
	github.com/go-chi/chi/v5 v5.5.0 // indirect
	github.com/joho/godotenv v1.5.1 // indirect
	golang.org/x/crypto v0.62.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/term v0.49.0 // indirect
)

// For working on the package inside the framework repo; ignored by apps
// that install it.
replace github.com/Ardiputra614/arves-go => ../..
