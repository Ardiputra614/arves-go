package errs

// entry is one error code in both languages.
type entry struct {
	Status int
	EN, ID Text
}

// catalog lists every error code of the framework. Codes never change
// between languages, so a code can be searched for online or explained
// with arves explain.
var catalog = map[string]entry{
	"ARV-CFG-001": {
		EN: Text{
			Message: "%s is empty",
			Cause:   "this setting is required when APP_ENV=production.",
			Fix:     "set %s in .env; for APP_KEY run arves key:generate.",
		},
		ID: Text{
			Message: "%s kosong",
			Cause:   "pengaturan ini wajib saat APP_ENV=production.",
			Fix:     "isi %s di .env; untuk APP_KEY jalankan arves key:generate.",
		},
	},
	"ARV-CFG-002": {
		EN: Text{
			Message: "time zone %q is not known",
			Cause:   "APP_TIMEZONE must be an IANA name such as Asia/Jakarta.",
			Fix:     "fix APP_TIMEZONE in .env, for example APP_TIMEZONE=Asia/Jakarta.",
		},
		ID: Text{
			Message: "zona waktu %q tidak dikenal",
			Cause:   "APP_TIMEZONE harus berupa nama IANA seperti Asia/Jakarta.",
			Fix:     "perbaiki APP_TIMEZONE di .env, misalnya APP_TIMEZONE=Asia/Jakarta.",
		},
	},
	"ARV-CFG-003": {
		EN: Text{
			Message: "language %q is not supported",
			Cause:   "APP_LANG can only be en or id.",
			Fix:     "set APP_LANG=en or APP_LANG=id in .env.",
		},
		ID: Text{
			Message: "bahasa %q tidak didukung",
			Cause:   "APP_LANG hanya bisa en atau id.",
			Fix:     "isi APP_LANG=en atau APP_LANG=id di .env.",
		},
	},
	"ARV-CFG-004": {
		EN: Text{
			Message: "%s=%q is not a valid number",
			Cause:   "this setting must be a whole number.",
			Fix:     "fix %s in .env, for example APP_PORT=8080.",
		},
		ID: Text{
			Message: "%s=%q bukan angka yang benar",
			Cause:   "pengaturan ini harus berupa bilangan bulat.",
			Fix:     "perbaiki %s di .env, misalnya APP_PORT=8080.",
		},
	},
	"ARV-CFG-005": {
		EN: Text{
			Message: "APP_ENV=%q is not known",
			Cause:   "APP_ENV can only be local, testing or production.",
			Fix:     "set APP_ENV=local while coding and APP_ENV=production on the server.",
		},
		ID: Text{
			Message: "APP_ENV=%q tidak dikenal",
			Cause:   "APP_ENV hanya bisa local, testing atau production.",
			Fix:     "isi APP_ENV=local saat coding dan APP_ENV=production di server.",
		},
	},
	"ARV-ROUTE-001": {
		EN: Text{
			Message: "route name %q is used twice",
			Cause:   "it was already given to %[2]s.",
			Fix:     "rename one of them; route names must be unique.",
		},
		ID: Text{
			Message: "nama rute %q dipakai dua kali",
			Cause:   "nama itu sudah dipakai di %[2]s.",
			Fix:     "ganti salah satu nama; nama rute harus unik.",
		},
	},
	"ARV-ROUTE-002": {
		EN: Text{
			Message: "route name %q does not exist",
			Cause:   "no route was given this name with .Name(...).",
			Fix:     "check the spelling, or add .Name(%q) to the route in routes/web.go.",
		},
		ID: Text{
			Message: "nama rute %q tidak ada",
			Cause:   "belum ada rute yang diberi nama ini lewat .Name(...).",
			Fix:     "cek ejaannya, atau tambah .Name(%q) di rute pada routes/web.go.",
		},
	},
	"ARV-ROUTE-003": {
		EN: Text{
			Message: "route %q needs %d value(s), got %d",
			Cause:   "the path has {placeholders} that must all be filled.",
			Fix:     "pass one value for each {placeholder}, in order.",
		},
		ID: Text{
			Message: "rute %q butuh %d nilai, diberi %d",
			Cause:   "path punya {placeholder} yang semuanya harus diisi.",
			Fix:     "beri satu nilai untuk setiap {placeholder}, sesuai urutan.",
		},
	},
	"ARV-ROUTE-404": {
		Status: 404,
		EN:     Text{Message: "page %s not found"},
		ID:     Text{Message: "halaman %s tidak ditemukan"},
	},
	"ARV-ROUTE-405": {
		Status: 405,
		EN:     Text{Message: "method %s is not allowed for %s"},
		ID:     Text{Message: "method %s tidak diizinkan untuk %s"},
	},
	"ARV-VIEW-001": {
		EN: Text{
			Message: "view %q not found",
			Cause:   "there is no file %[2]s in the views folder.",
			Fix:     "create the file, or fix the name passed to c.View.",
		},
		ID: Text{
			Message: "view %q tidak ditemukan",
			Cause:   "tidak ada file %[2]s di folder views.",
			Fix:     "buat file itu, atau perbaiki nama yang dikirim ke c.View.",
		},
	},
	"ARV-VIEW-002": {
		EN: Text{
			Message: "template syntax error: %s",
			Cause:   "a {{ }} tag is not closed or not written correctly.",
			Fix:     "check the line above; every {{ if }}, {{ range }} and {{ define }} needs {{ end }}.",
		},
		ID: Text{
			Message: "penulisan template salah: %s",
			Cause:   "ada tag {{ }} yang tidak ditutup atau salah tulis.",
			Fix:     "cek baris di atas; setiap {{ if }}, {{ range }} dan {{ define }} butuh {{ end }}.",
		},
	},
	"ARV-VIEW-003": {
		EN: Text{
			Message: "template failed while rendering: %s",
			Cause:   "the data sent to the view does not have the field or value used here.",
			Fix:     "check the field name, or send it from the controller with c.View(...).",
		},
		ID: Text{
			Message: "template gagal saat dirender: %s",
			Cause:   "data yang dikirim ke view tidak punya field atau nilai yang dipakai di sini.",
			Fix:     "cek nama field, atau kirim datanya dari controller lewat c.View(...).",
		},
	},
	"ARV-VIEW-004": {
		EN: Text{
			Message: "layout %q not found",
			Cause:   "the page asks for layouts/%s.html, which does not exist.",
			Fix:     "create the layout, or change the {{/* layout: name */}} line of the page.",
		},
		ID: Text{
			Message: "layout %q tidak ditemukan",
			Cause:   "halaman meminta layouts/%s.html, yang tidak ada.",
			Fix:     "buat layout itu, atau ubah baris {{/* layout: nama */}} di halaman.",
		},
	},
	"ARV-VIEW-005": {
		EN: Text{
			Message: "this app has no views",
			Cause:   "the app was started in API mode, or without a views folder.",
			Fix:     "answer with c.JSON(...), or pass Views to foundation.New.",
		},
		ID: Text{
			Message: "app ini tidak punya view",
			Cause:   "app dijalankan dalam mode API, atau tanpa folder views.",
			Fix:     "jawab dengan c.JSON(...), atau isi Views di foundation.New.",
		},
	},
	"ARV-VIEW-007": {
		EN: Text{
			Message: "unknown function %q",
			Cause:   "typo in a template helper name, or the helper is not registered.",
			Fix:     "check the spelling; helpers: asset, route, rupiah, date, datetime, dict, upper, lower.",
		},
		ID: Text{
			Message: "fungsi %q tidak dikenal",
			Cause:   "salah ketik nama helper template, atau helper belum didaftarkan.",
			Fix:     "cek ejaannya; helper: asset, route, rupiah, date, datetime, dict, upper, lower.",
		},
	},
	"ARV-HTTP-001": {
		EN: Text{
			Message: "cannot listen on %s",
			Cause:   "another program already uses this port, or the port needs more rights.",
			Fix:     "stop the other program, or set another APP_PORT in .env.",
		},
		ID: Text{
			Message: "tidak bisa membuka port %s",
			Cause:   "port ini sudah dipakai program lain, atau butuh hak akses lebih.",
			Fix:     "hentikan program lain itu, atau isi APP_PORT lain di .env.",
		},
	},
	"ARV-HTTP-500": {
		Status: 500,
		EN: Text{
			Message: "the handler stopped with a panic: %s",
			Cause:   "the code at this line crashed, often a nil value or an index out of range.",
			Fix:     "check the value used on this line before it is used.",
		},
		ID: Text{
			Message: "handler berhenti karena panic: %s",
			Cause:   "kode di baris ini crash, sering karena nilai nil atau indeks di luar batas.",
			Fix:     "cek nilai yang dipakai di baris ini sebelum dipakai.",
		},
	},
	"ARV-HTTP-413": {
		Status: 413,
		EN: Text{
			Message: "request body is larger than %d bytes",
			Cause:   "the upload or form is bigger than the limit.",
			Fix:     "send a smaller body, or raise the limit with middleware.BodyLimit.",
		},
		ID: Text{
			Message: "isi request lebih besar dari %d byte",
			Cause:   "upload atau form lebih besar dari batas.",
			Fix:     "kirim isi yang lebih kecil, atau naikkan batas lewat middleware.BodyLimit.",
		},
	},
}
