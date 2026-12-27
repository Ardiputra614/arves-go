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
	"ARV-CFG-009": {
		EN: Text{Message: "TRUSTED_PROXIES=%s trusts everybody", Cause: "any visitor could then pick their own IP address and pass the rate limits.", Fix: "list only your own proxies, such as 127.0.0.1/8 or the network of your load balancer."},
		ID: Text{Message: "TRUSTED_PROXIES=%s mempercayai semua orang", Cause: "pengunjung mana pun bisa memilih alamat IP sendiri dan melewati rate limit.", Fix: "isi hanya proxy milikmu, misalnya 127.0.0.1/8 atau jaringan load balancer."},
	},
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
	"ARV-CFG-006": {
		EN: Text{
			Message: "APP_KEY or APP_PREVIOUS_KEYS cannot be used",
			Cause:   "a key is shorter than 32 bytes or its base64 is broken.",
			Fix:     "run arves key:generate for a new APP_KEY.",
		},
		ID: Text{
			Message: "APP_KEY atau APP_PREVIOUS_KEYS tidak bisa dipakai",
			Cause:   "ada kunci yang kurang dari 32 byte atau base64-nya rusak.",
			Fix:     "jalankan arves key:generate untuk APP_KEY baru.",
		},
	}, "ARV-CFG-007": {
		EN: Text{Message: "APP_KEY is too weak for production", Cause: "it is shorter than 32 bytes or made of a few repeated characters, so it can be guessed.", Fix: "run arves key:generate and put the new key in .env (keep the old one in APP_PREVIOUS_KEYS)."},
		ID: Text{Message: "APP_KEY terlalu lemah untuk production", Cause: "kuncinya kurang dari 32 byte atau hanya beberapa karakter berulang, jadi bisa ditebak.", Fix: "jalankan arves key:generate dan isi kunci baru di .env (simpan yang lama di APP_PREVIOUS_KEYS)."},
	},
	"ARV-CFG-008": {
		EN: Text{Message: "APP_DEBUG=true in production", Cause: "debug pages show code, settings and errors to every visitor.", Fix: "set APP_DEBUG=false; to debug a live server on purpose, also set APP_DEBUG_IN_PRODUCTION=true."},
		ID: Text{Message: "APP_DEBUG=true di production", Cause: "halaman debug menampilkan kode, pengaturan dan error ke semua pengunjung.", Fix: "isi APP_DEBUG=false; untuk sengaja debug server live, isi juga APP_DEBUG_IN_PRODUCTION=true."},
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
	"ARV-DB-001": {
		EN: Text{
			Message: "database %q is not known",
			Cause:   "DB_CONNECTION can be sqlite, postgres, mysql, mariadb or sqlserver.",
			Fix:     "fix DB_CONNECTION in .env, or register a dialect for your database.",
		},
		ID: Text{
			Message: "database %q tidak dikenal",
			Cause:   "DB_CONNECTION bisa sqlite, postgres, mysql, mariadb atau sqlserver.",
			Fix:     "perbaiki DB_CONNECTION di .env, atau daftarkan dialek untuk database itu.",
		},
	},
	"ARV-DB-002": {
		EN: Text{
			Message: "no driver for %s is loaded",
			Cause:   "the core does not include database drivers, to stay small.",
			Fix:     "add import _ \"%[2]s\" in main.go.",
		},
		ID: Text{
			Message: "driver %s belum dimuat",
			Cause:   "inti tidak membawa driver database supaya tetap kecil.",
			Fix:     "tambah import _ \"%[2]s\" di main.go.",
		},
	},
	"ARV-DB-003": {
		EN: Text{
			Message: "cannot connect to database %q",
			Cause:   "the server is down, or DB_DSN (or DATABASE_URL) has a wrong host, port, user or password.",
			Fix:     "check DB_DSN or DATABASE_URL and that the database server is running.",
		},
		ID: Text{
			Message: "tidak bisa terhubung ke database %q",
			Cause:   "server mati, atau DB_DSN (atau DATABASE_URL) salah host, port, user atau password.",
			Fix:     "cek DB_DSN atau DATABASE_URL dan pastikan server database berjalan.",
		},
	},
	"ARV-DB-004": {
		EN: Text{
			Message: "query failed: %s",
			Cause:   "the database refused the query; the reason is in the wrapped error.",
			Fix:     "check table and column names, and that migrations have run.",
		},
		ID: Text{
			Message: "query gagal: %s",
			Cause:   "database menolak query; alasannya ada di error di dalamnya.",
			Fix:     "cek nama tabel dan kolom, dan pastikan migrasi sudah dijalankan.",
		},
	},
	"ARV-DB-005": {
		EN: Text{
			Message: "database connection %q was not added",
			Cause:   "no connection was registered under this name.",
			Fix:     "call database.Add(%q, db) at start, or use the default connection.",
		},
		ID: Text{
			Message: "koneksi database %q belum ditambahkan",
			Cause:   "belum ada koneksi yang didaftarkan dengan nama ini.",
			Fix:     "panggil database.Add(%q, db) saat start, atau pakai koneksi bawaan.",
		},
	},
	"ARV-DB-006": {
		EN: Text{
			Message: "%q is not a valid column name",
			Cause:   "only letters, digits and _ are allowed, to keep SQL injection out.",
			Fix:     "use the real column name; never pass user input as a column name.",
		},
		ID: Text{
			Message: "%q bukan nama kolom yang sah",
			Cause:   "hanya huruf, angka dan _ yang boleh, supaya aman dari SQL injection.",
			Fix:     "pakai nama kolom asli; jangan kirim input pengguna sebagai nama kolom.",
		},
	},
	"ARV-DB-007": {
		EN: Text{
			Message: "Where(%q) needs a value",
			Cause:   "Where takes (column, value) or (column, operator, value).",
			Fix:     "write Where(\"price\", 100) or Where(\"price\", \">\", 100).",
		},
		ID: Text{
			Message: "Where(%q) butuh nilai",
			Cause:   "Where menerima (kolom, nilai) atau (kolom, operator, nilai).",
			Fix:     "tulis Where(\"price\", 100) atau Where(\"price\", \">\", 100).",
		},
	},
	"ARV-DB-008": {
		EN: Text{
			Message: "operator %q is not allowed",
			Cause:   "only =, !=, <>, <, <=, >, >=, like and not like can be used.",
			Fix:     "use one of these, or WhereIn, WhereNull or WhereRaw.",
		},
		ID: Text{
			Message: "operator %q tidak diizinkan",
			Cause:   "hanya =, !=, <>, <, <=, >, >=, like dan not like yang boleh.",
			Fix:     "pakai salah satunya, atau WhereIn, WhereNull atau WhereRaw.",
		},
	},
	"ARV-DB-009": {
		EN: Text{
			Message: "relation %q does not exist on %s",
			Cause:   "With can only load fields that have a rel:\"...\" tag.",
			Fix:     "check the field name, or add rel:\"belongs_to\" (or has_many...) to it.",
		},
		ID: Text{
			Message: "relasi %q tidak ada di %s",
			Cause:   "With hanya bisa memuat field yang punya tag rel:\"...\".",
			Fix:     "cek nama field, atau tambah rel:\"belongs_to\" (atau has_many...) di field itu.",
		},
	},
	"ARV-DB-010": {
		EN: Text{
			Message: "Upsert needs unique columns",
			Cause:   "the database must know which columns identify an existing row.",
			Fix:     "pass the unique columns, for example []string{\"sku\"}.",
		},
		ID: Text{
			Message: "Upsert butuh kolom unik",
			Cause:   "database harus tahu kolom mana yang menandai baris yang sudah ada.",
			Fix:     "isi kolom unik, misalnya []string{\"sku\"}.",
		},
	},
	"ARV-DB-011": {
		EN: Text{
			Message: "%s is not supported on %s yet",
			Cause:   "this database needs a different statement that is not built in yet.",
			Fix:     "use a transaction with Update and Create, or db.Exec with your own SQL.",
		},
		ID: Text{
			Message: "%s belum didukung di %s",
			Cause:   "database ini butuh perintah lain yang belum ada bawaannya.",
			Fix:     "pakai transaksi dengan Update dan Create, atau db.Exec dengan SQL sendiri.",
		},
	},
	"ARV-DB-012": {
		EN: Text{
			Message: "%s has no id column",
			Cause:   "Save matches the row by id.",
			Fix:     "embed database.Model, or add an ID int64 `db:\"id\"` field.",
		},
		ID: Text{
			Message: "%s tidak punya kolom id",
			Cause:   "Save mencari baris lewat id.",
			Fix:     "embed database.Model, atau tambah field ID int64 `db:\"id\"`.",
		},
	},
	"ARV-DB-013": {
		EN: Text{
			Message: "%s does not use soft delete",
			Cause:   "Restore only works on models that embed database.SoftDeletes.",
			Fix:     "embed database.SoftDeletes and add t.SoftDeletes() in its migration.",
		},
		ID: Text{
			Message: "%s tidak memakai soft delete",
			Cause:   "Restore hanya untuk model yang embed database.SoftDeletes.",
			Fix:     "embed database.SoftDeletes dan tambah t.SoftDeletes() di migrasinya.",
		},
	},
	"ARV-DB-014": {
		EN: Text{
			Message: "cannot read a row into %s",
			Cause:   "a column type does not fit the Go field type.",
			Fix:     "make the field type match the column, for example int64 for BIGINT.",
		},
		ID: Text{
			Message: "tidak bisa membaca baris ke %s",
			Cause:   "tipe kolom tidak cocok dengan tipe field Go.",
			Fix:     "samakan tipe field dengan kolom, misalnya int64 untuk BIGINT.",
		},
	},
	"ARV-DB-015": {
		EN: Text{
			Message: "column %q is missing on %s",
			Cause:   "the relation needs this foreign key column.",
			Fix:     "add the column in a migration, or set fk=... in the rel tag.",
		},
		ID: Text{
			Message: "kolom %q tidak ada di %s",
			Cause:   "relasi ini butuh kolom foreign key tersebut.",
			Fix:     "tambah kolom lewat migrasi, atau isi fk=... di tag rel.",
		},
	},
	"ARV-DB-016": {
		EN: Text{
			Message: "relation kind %q on %s is not known",
			Cause:   "rel can be belongs_to, has_one, has_many or many_to_many.",
			Fix:     "fix the rel:\"...\" tag on the field.",
		},
		ID: Text{
			Message: "jenis relasi %q di %s tidak dikenal",
			Cause:   "rel bisa belongs_to, has_one, has_many atau many_to_many.",
			Fix:     "perbaiki tag rel:\"...\" di field itu.",
		},
	},
	"ARV-DB-404": {
		Status: 404,
		EN:     Text{Message: "%s not found"},
		ID:     Text{Message: "%s tidak ditemukan"},
	},
	"ARV-MIG-001": {
		EN: Text{
			Message: "migration %q is registered twice",
			Cause:   "two files call migrate.Register with the same name.",
			Fix:     "rename one migration; names must be unique.",
		},
		ID: Text{
			Message: "migrasi %q didaftarkan dua kali",
			Cause:   "dua file memanggil migrate.Register dengan nama yang sama.",
			Fix:     "ganti nama salah satu migrasi; nama harus unik.",
		},
	},
	"ARV-MIG-002": {
		EN: Text{
			Message: "migration %q failed",
			Cause:   "the SQL in this migration was refused; it was rolled back where possible.",
			Fix:     "read the error inside, fix the migration and run it again.",
		},
		ID: Text{
			Message: "migrasi %q gagal",
			Cause:   "SQL di migrasi ini ditolak; perubahan dibatalkan jika database mendukung.",
			Fix:     "baca error di dalamnya, perbaiki migrasi lalu jalankan lagi.",
		},
	},
	"ARV-MIG-003": {
		EN: Text{
			Message: "migration %q cannot be undone",
			Cause:   "it was registered without a Down function.",
			Fix:     "add a Down function that reverses Up.",
		},
		ID: Text{
			Message: "migrasi %q tidak bisa dibatalkan",
			Cause:   "migrasi ini didaftarkan tanpa fungsi Down.",
			Fix:     "tambah fungsi Down yang membalik Up.",
		},
	},
	"ARV-MIG-004": {
		EN: Text{
			Message: "time:utc cannot run: %s",
			Cause:   "only an explicit offset on MySQL, MariaDB, PostgreSQL or SQL Server is supported.",
			Fix:     "use time:utc --from=+07:00 (your old server's offset); see docs/upgrade.md.",
		},
		ID: Text{
			Message: "time:utc tidak bisa dijalankan: %s",
			Cause:   "hanya offset yang jelas di MySQL, MariaDB, PostgreSQL atau SQL Server yang didukung.",
			Fix:     "pakai time:utc --from=+07:00 (offset server lama); lihat docs/upgrade.md.",
		},
	},
	"ARV-MIG-005": {
		EN: Text{
			Message: "times were already converted on %s",
			Cause:   "running time:utc twice would move every time value a second time.",
			Fix:     "nothing to do. To undo, restore the backup you made before converting.",
		},
		ID: Text{
			Message: "waktu sudah pernah diubah pada %s",
			Cause:   "menjalankan time:utc dua kali akan menggeser semua waktu sekali lagi.",
			Fix:     "tidak perlu apa-apa. Untuk membatalkan, pulihkan backup sebelum diubah.",
		},
	},
	"ARV-MIG-006": {
		EN: Text{
			Message: "table %q is not safe to convert: %s",
			Cause:   "time:utc changes all tables in one transaction, or nothing.",
			Fix:     "fix the table, or leave it out with --skip=NAME and convert it yourself.",
		},
		ID: Text{
			Message: "tabel %q belum aman diubah: %s",
			Cause:   "time:utc mengubah semua tabel dalam satu transaksi, atau tidak sama sekali.",
			Fix:     "perbaiki tabelnya, atau lewati dengan --skip=NAMA lalu ubah sendiri.",
		},
	},
	"ARV-SEED-001": {
		EN: Text{
			Message: "seeder %q does not exist",
			Cause:   "no seeder was registered with this name.",
			Fix:     "check the name, or call seed.Register in database/seeders.",
		},
		ID: Text{
			Message: "seeder %q tidak ada",
			Cause:   "belum ada seeder yang didaftarkan dengan nama ini.",
			Fix:     "cek namanya, atau panggil seed.Register di database/seeders.",
		},
	},
	"ARV-CHECK-001": {
		EN: Text{
			Message: "arves check found %d problem(s) to fix",
			Cause:   "each ERROR line above can break or expose the app in production.",
			Fix:     "fix the ERROR lines, then run arves check again.",
		},
		ID: Text{
			Message: "arves check menemukan %d masalah",
			Cause:   "setiap baris ERROR di atas bisa merusak atau membuka celah app di production.",
			Fix:     "perbaiki baris ERROR, lalu jalankan arves check lagi.",
		},
	},
	"ARV-CLI-001": {
		EN: Text{
			Message: "command %q is not known",
			Cause:   "this command does not exist in arves or in the app.",
			Fix:     "run arves help to see every command.",
		},
		ID: Text{
			Message: "perintah %q tidak dikenal",
			Cause:   "perintah ini tidak ada di arves atau di app.",
			Fix:     "jalankan arves help untuk melihat semua perintah.",
		},
	},
	"ARV-CLI-002": {
		EN: Text{
			Message: "folder %q already exists",
			Cause:   "arves new will not write over an existing folder.",
			Fix:     "pick another name, or remove the folder first.",
		},
		ID: Text{
			Message: "folder %q sudah ada",
			Cause:   "arves new tidak menimpa folder yang sudah ada.",
			Fix:     "pilih nama lain, atau hapus folder itu dulu.",
		},
	},
	"ARV-CLI-003": {
		EN: Text{
			Message: "%q is not a valid name",
			Cause:   "names may use letters, digits, - and _ and must start with a letter.",
			Fix:     "for example: arves new toko or arves make:model Product.",
		},
		ID: Text{
			Message: "%q bukan nama yang sah",
			Cause:   "nama boleh huruf, angka, - dan _ dan harus diawali huruf.",
			Fix:     "contoh: arves new toko atau arves make:model Product.",
		},
	},
	"ARV-CLI-004": {
		EN: Text{
			Message: "this folder is not an ARVES GO project",
			Cause:   "there is no go.mod here that uses github.com/Ardiputra614/arves-go.",
			Fix:     "run the command inside your project folder, or create one with arves new.",
		},
		ID: Text{
			Message: "folder ini bukan proyek ARVES GO",
			Cause:   "tidak ada go.mod yang memakai github.com/Ardiputra614/arves-go di sini.",
			Fix:     "jalankan perintah di dalam folder proyek, atau buat dengan arves new.",
		},
	},
	"ARV-CLI-005": {
		EN: Text{
			Message: "file %q already exists",
			Cause:   "make:* will not write over your code.",
			Fix:     "pick another name, or delete the file if you want it generated again.",
		},
		ID: Text{
			Message: "file %q sudah ada",
			Cause:   "make:* tidak menimpa kode kamu.",
			Fix:     "pilih nama lain, atau hapus file itu jika ingin dibuat ulang.",
		},
	},
	"ARV-CLI-006": {
		EN: Text{
			Message: "%s refused in production",
			Cause:   "it deletes every table and all their data.",
			Fix:     "add --force only if you are sure, and make a backup first with backup:run.",
		},
		ID: Text{
			Message: "%s ditolak di production",
			Cause:   "perintah ini menghapus semua tabel beserta datanya.",
			Fix:     "tambah --force hanya jika yakin, dan buat backup dulu dengan backup:run.",
		},
	},
	"ARV-CLI-007": {
		EN: Text{
			Message: "no log file in storage/logs",
			Cause:   "the app writes logs to the terminal unless LOG_CHANNEL=daily.",
			Fix:     "set LOG_CHANNEL=daily in .env, start the app, then run log:tail again.",
		},
		ID: Text{
			Message: "tidak ada file log di storage/logs",
			Cause:   "app menulis log ke terminal kecuali LOG_CHANNEL=daily.",
			Fix:     "isi LOG_CHANNEL=daily di .env, jalankan app, lalu ulangi log:tail.",
		},
	},
	"ARV-CLI-008": {
		EN: Text{Message: "unknown error code %s", Cause: "the code is not in the ARVES GO catalog.", Fix: "run arves explain with no code to list every code."},
		ID: Text{Message: "kode error %s tidak dikenal", Cause: "kode itu tidak ada di katalog ARVES GO.", Fix: "jalankan arves explain tanpa kode untuk melihat semua kode."},
	},
	"ARV-CLI-009": {
		EN: Text{Message: "%q has no built-in template", Cause: "only files that arves new writes can be restored: %[2]s.", Fix: "restore your own files with git, for example git checkout -- FILE."},
		ID: Text{Message: "%q tidak punya template bawaan", Cause: "hanya file buatan arves new yang bisa dipulihkan: %[2]s.", Fix: "pulihkan file buatanmu lewat git, misalnya git checkout -- FILE."},
	},
	"ARV-CLI-010": {
		EN: Text{Message: "AGENTS.md has no arves markers", Cause: "it was made by an older arves, so the built-in part cannot be found.", Fix: "run arves file:restore AGENTS.md --force, then copy your notes from AGENTS.md.bak."},
		ID: Text{Message: "AGENTS.md tidak punya penanda arves", Cause: "file dibuat oleh arves lama, jadi bagian bawaannya tidak bisa ditemukan.", Fix: "jalankan arves file:restore AGENTS.md --force, lalu salin catatanmu dari AGENTS.md.bak."},
	},
	"ARV-CLI-011": {
		EN: Text{Message: "model %s not found in app/models", Cause: "make:api-resource reads the model's fields.", Fix: "make the model first with arves make:model NAME, or check the spelling."},
		ID: Text{Message: "model %s tidak ada di app/models", Cause: "make:api-resource membaca field model itu.", Fix: "buat modelnya dulu dengan arves make:model NAMA, atau cek ejaannya."},
	},
	"ARV-CLI-012": {
		EN: Text{Message: "%q is not a valid Go module path", Cause: "a module path is letters, digits and . - _ ~ / with no spaces, no .. and no leading or trailing /.", Fix: "for example: arves new toko --module github.com/you/toko."},
		ID: Text{Message: "%q bukan path module Go yang sah", Cause: "path module berisi huruf, angka dan . - _ ~ / tanpa spasi, tanpa .. dan tanpa / di awal atau akhir.", Fix: "contoh: arves new toko --module github.com/kamu/toko."},
	},
	"ARV-CSS-001": {
		EN: Text{Message: "no Tailwind CSS program for %s", Cause: "arves knows the checked download only for Linux, macOS and Windows on x64 and arm64.", Fix: "install Tailwind yourself and set ARVES_TAILWIND=/path/to/tailwindcss."},
		ID: Text{Message: "tidak ada program Tailwind CSS untuk %s", Cause: "arves hanya punya unduhan yang dicek untuk Linux, macOS dan Windows x64 dan arm64.", Fix: "pasang Tailwind sendiri lalu isi ARVES_TAILWIND=/lokasi/tailwindcss."},
	},
	"ARV-CSS-002": {
		EN: Text{Message: "cannot download Tailwind CSS", Cause: "the download from %s failed; the network may be offline or blocked.", Fix: "try again online, or download it yourself and set ARVES_TAILWIND=/path/to/tailwindcss."},
		ID: Text{Message: "Tailwind CSS tidak bisa diunduh", Cause: "unduhan dari %s gagal; internet mungkin mati atau diblokir.", Fix: "coba lagi saat online, atau unduh sendiri lalu isi ARVES_TAILWIND=/lokasi/tailwindcss."},
	},
	"ARV-CSS-003": {
		EN: Text{Message: "Tailwind CSS download %s does not match its checksum", Cause: "the file is damaged or not the official one (got %s); it was deleted and not run.", Fix: "try again; if it keeps failing, download it yourself from the Tailwind CSS releases page."},
		ID: Text{Message: "unduhan Tailwind CSS %s tidak cocok dengan checksum", Cause: "file rusak atau bukan yang resmi (dapat %s); file dihapus dan tidak dijalankan.", Fix: "coba lagi; jika tetap gagal, unduh sendiri dari halaman rilis Tailwind CSS."},
	},
	"ARV-CSS-004": {
		EN: Text{Message: "API projects have no pages to style", Cause: "Tailwind CSS is for views, and APP_API=true projects have none.", Fix: "style your separate frontend there, or start a web project with arves new."},
		ID: Text{Message: "proyek API tidak punya halaman untuk diberi gaya", Cause: "Tailwind CSS untuk view, dan proyek APP_API=true tidak punya view.", Fix: "atur gaya di frontend terpisahmu, atau buat proyek web dengan arves new."},
	},
	"ARV-DB-017": {
		EN: Text{Message: "%s belongs to a tenant, but this query has none", Cause: "the request has no tenant, so the query would reach every tenant's rows.", Fix: "add tenant.Middleware to the route, or use WithoutTenant(\"why\") for cross-tenant jobs."},
		ID: Text{Message: "%s milik satu tenant, tapi query ini tanpa tenant", Cause: "request tidak punya tenant, jadi query akan mengenai data semua tenant.", Fix: "pasang tenant.Middleware di rute, atau WithoutTenant(\"alasan\") untuk tugas lintas tenant."},
	},
	"ARV-DB-018": {
		EN: Text{Message: "%s row belongs to another tenant", Cause: "a write may not set or change tenant_id to a tenant other than the request's.", Fix: "leave TenantID empty; the query builder fills it from the request."},
		ID: Text{Message: "baris %s milik tenant lain", Cause: "penulisan tidak boleh mengisi atau mengubah tenant_id ke tenant selain milik request.", Fix: "biarkan TenantID kosong; query builder mengisinya dari request."},
	},
	"ARV-DB-019": {
		EN: Text{Message: "upsert on %s needs tenant_id in its unique columns", Cause: "without it, a row of another tenant with the same key would be overwritten.", Fix: "add tenant_id to the unique list and to the table's unique index."},
		ID: Text{Message: "upsert di %s butuh tenant_id di kolom unik", Cause: "tanpa itu, baris tenant lain dengan kunci sama bisa tertimpa.", Fix: "tambahkan tenant_id ke daftar unik dan ke indeks unik tabelnya."},
	},
	"ARV-DB-020": {
		EN: Text{Message: "WhereRaw condition %q is not one complete condition", Cause: "its parentheses or quotes do not close, or it has a comment (--, /*, #) or \";\" that could cut off the tenant or soft delete scope.", Fix: "write one condition with ? marks for values, or use Where, WhereIn and WhereContains."},
		ID: Text{Message: "kondisi WhereRaw %q bukan satu kondisi utuh", Cause: "kurung atau tanda kutipnya tidak tertutup, atau ada komentar (--, /*, #) atau \";\" yang bisa memotong batas tenant atau soft delete.", Fix: "tulis satu kondisi dengan tanda ? untuk nilai, atau pakai Where, WhereIn dan WhereContains."},
	},
	"ARV-DB-021": {
		EN: Text{Message: "DATABASE_URL cannot be read", Cause: "it must look like postgres://user:pass@host:5432/name, or start with mysql or sqlite.", Fix: "correct it (write a / in the password as %%2F, an @ as %%40), or fill in DB_DSN."},
		ID: Text{Message: "DATABASE_URL tidak bisa dibaca", Cause: "bentuknya harus postgres://user:pass@host:5432/nama, atau berawalan mysql atau sqlite.", Fix: "betulkan (tulis / di password sebagai %%2F, @ sebagai %%40), atau isi DB_DSN."},
	},
	"ARV-DB-022": {
		EN: Text{Message: "DATABASE_URL is for %s, but DB_CONNECTION is %s", Cause: "the two settings point to different kinds of databases.", Fix: "empty DB_CONNECTION to use DATABASE_URL, or fill in DB_DSN for %[2]s."},
		ID: Text{Message: "DATABASE_URL untuk %s, tetapi DB_CONNECTION berisi %s", Cause: "dua pengaturan ini menunjuk jenis database yang berbeda.", Fix: "kosongkan DB_CONNECTION untuk memakai DATABASE_URL, atau isi DB_DSN untuk %[2]s."},
	},
	"ARV-DB-023": {
		EN: Text{Message: "WithoutTenant on %s needs a reason", Cause: "every query across tenants is written to the audit trail with why it ran.", Fix: "pass a short reason, such as WithoutTenant(\"monthly report\")."},
		ID: Text{Message: "WithoutTenant di %s butuh alasan", Cause: "setiap query lintas tenant dicatat di jejak audit beserta alasannya.", Fix: "isi alasan singkat, misalnya WithoutTenant(\"laporan bulanan\")."},
	},
	"ARV-DB-024": {
		Status: 403,
		EN:     Text{Message: "cross-tenant query on %s was refused", Cause: "the check set with GuardCrossTenant said no.", Fix: "run it where that check allows it, or change the check."},
		ID:     Text{Message: "query lintas tenant di %s ditolak", Cause: "pemeriksaan dari GuardCrossTenant menolaknya.", Fix: "jalankan di tempat yang diizinkan, atau ubah pemeriksaannya."},
	},
	"ARV-DB-025": {
		EN: Text{Message: "tenant SQL has no {tenant} mark", Cause: "TenantQuery and TenantExec put the request's tenant where {tenant} stands.", Fix: "add the condition, for example WHERE tenant_id = {tenant}."},
		ID: Text{Message: "SQL tenant tidak punya tanda {tenant}", Cause: "TenantQuery dan TenantExec menaruh tenant request di tempat {tenant}.", Fix: "tambahkan kondisinya, misalnya WHERE tenant_id = {tenant}."},
	},
	"ARV-TNT-001": {
		EN: Text{Message: "tenant.Middleware has no allow check, so every request gets 403", Cause: "a tenant id alone does not prove the caller may use it.", Fix: "pass a membership check, or use tenant.Public for pages anyone may see."},
		ID: Text{Message: "tenant.Middleware tanpa pemeriksaan allow, semua request ditolak 403", Cause: "id tenant saja tidak membuktikan pemanggilnya berhak.", Fix: "beri pemeriksaan keanggotaan, atau tenant.Public untuk halaman umum."},
	},
	"ARV-NTF-001": {
		EN: Text{Message: "notification channel %q is not installed", Cause: "a package adds it with notify.Extend when the app starts; none did.", Fix: "run arves install %[1]s, then restart the app."},
		ID: Text{Message: "saluran notifikasi %q belum terpasang", Cause: "paket menambahkannya dengan notify.Extend saat app mulai; belum ada.", Fix: "jalankan arves install %[1]s, lalu jalankan ulang app."},
	},
	"ARV-PKG-001": {
		EN: Text{
			Message: "%s is not an official package",
			Cause:   "unknown packages run code in your app with full access.",
			Fix:     "read its source, then run arves install again with --yes.",
		},
		ID: Text{
			Message: "%s bukan paket resmi",
			Cause:   "paket tak dikenal menjalankan kode di app kamu dengan akses penuh.",
			Fix:     "baca kodenya dulu, lalu jalankan arves install lagi dengan --yes.",
		},
	},
	"ARV-PKG-002": {
		EN: Text{
			Message: "%s is not an ARVES GO package",
			Cause:   "it has no readable arves-package.json at its root.",
			Fix:     "ask its author, or wire it by hand in app/providers/providers.go.",
		},
		ID: Text{
			Message: "%s bukan paket ARVES GO",
			Cause:   "paket ini tidak punya arves-package.json yang bisa dibaca.",
			Fix:     "tanya pembuatnya, atau pasang manual di app/providers/providers.go.",
		},
	},
	"ARV-PKG-003": {
		EN: Text{
			Message: "package %q is not installed",
			Cause:   "it is not listed in app/providers/providers.go.",
			Fix:     "check the name with: cat app/providers/providers.go.",
		},
		ID: Text{
			Message: "paket %q belum terpasang",
			Cause:   "paket ini tidak ada di app/providers/providers.go.",
			Fix:     "cek namanya di app/providers/providers.go.",
		},
	},
	"ARV-PKG-004": {
		EN: Text{
			Message: "ARVES Panel is not installed",
			Cause:   "make:resource adds pages to app/panel/panel.go, which does not exist.",
			Fix:     "run arves install panel first.",
		},
		ID: Text{
			Message: "ARVES Panel belum terpasang",
			Cause:   "make:resource menambah halaman ke app/panel/panel.go, yang belum ada.",
			Fix:     "jalankan arves install panel dulu.",
		},
	},
	"ARV-PKG-005": {
		EN: Text{
			Message: "model %s was not found or has no columns",
			Cause:   "make:resource reads db:\"...\" fields from app/models.",
			Fix:     "make the model first: arves make:model Name -m.",
		},
		ID: Text{
			Message: "model %s tidak ditemukan atau tanpa kolom",
			Cause:   "make:resource membaca field db:\"...\" di app/models.",
			Fix:     "buat modelnya dulu: arves make:model Nama -m.",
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
