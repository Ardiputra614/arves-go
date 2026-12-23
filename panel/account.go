package panel

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"strings"

	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/router"
	"github.com/Ardiputra614/arves-go/web"
)

// Account is the page where a panel user changes the password and turns
// two-factor login on or off. It needs the user_two_factors table
// (auth.RegisterTwoFactorMigrations), and a login that asks for the code (see
// auth.TwoFactorOn). With auth.Track, both changes log out the other devices.
type Account struct {
	// Find returns the login name (email) and the password hash of a user.
	Find func(ctx context.Context, id int64) (login, hash string, err error)
	// SavePassword stores a new password; hash it with auth.Hash.
	SavePassword func(ctx context.Context, id int64, password string) error
	MinPassword  int // default 10
	// QR draws a QR code as PNG. Without it the page shows only the secret to
	// type in the authenticator app. With github.com/skip2/go-qrcode:
	//
	//	QR: func(s string) ([]byte, error) { return qrcode.Encode(s, qrcode.Medium, 220) }
	QR func(text string) ([]byte, error)
	// Guard limits wrong passwords on this page per user; default 5 per 15
	// minutes, counted on this server. Give it a shared Store when the app runs
	// on several servers.
	Guard *auth.Guard

	panel *Panel
}

func (a *Account) mount(g *router.Router, p *Panel) {
	a.panel = p
	if a.MinPassword <= 0 {
		a.MinPassword = 10
	}
	if a.Guard == nil {
		a.Guard = auth.NewGuard(auth.GuardOptions{Name: "panel-account"})
	}
	g.Get("/account", func(c *web.Context) error { return a.page(c, nil, nil) }).Name("panel.account")
	g.Post("/account/password", a.password)
	g.Post("/account/two-factor/on", a.enable)
	g.Post("/account/two-factor/off", a.disable)
}

func (a *Account) page(c *web.Context, errs map[string]string, recovery []string) error {
	ctx, id := c.Context(), auth.ID(c)
	login, _, err := a.Find(ctx, id)
	if err != nil {
		return err
	}
	secret, err := auth.SetupTwoFactor(ctx, a.panel.App.DB, id)
	if err != nil {
		return err
	}
	data := web.Map{"Title": "Akun", "Login": login, "On": secret == "", "Secret": secret, "Err": errs, "Recovery": recovery, "Min": a.MinPassword}
	if secret == "" {
		if data["Left"], err = auth.RecoveryLeft(ctx, a.panel.App.DB, id); err != nil {
			return err
		}
	} else if a.QR != nil {
		png, err := a.QR(auth.TOTPURL(a.panel.cfg.Title, login, secret))
		if err != nil {
			return err
		}
		data["QR"] = template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(png)) // #nosec G203 -- drawn here, base64
	}
	if len(errs) > 0 {
		c.Status(http.StatusUnprocessableEntity)
	}
	return a.panel.page(c, "account", data)
}

// checkPassword returns the mistake to show, or "" when the current password
// was typed right. Whoever finds a browser that is still logged in may not
// guess the password without end.
func (a *Account) checkPassword(c *web.Context, field, wrong string) (string, error) {
	if wait := a.Guard.AllowUser(c); wait > 0 {
		return fmt.Sprintf("Terlalu banyak percobaan. Coba lagi %d menit lagi.", max(int(math.Ceil(wait.Minutes())), 1)), nil
	}
	_, hash, err := a.Find(c.Context(), auth.ID(c))
	if err != nil {
		return "", err
	}
	if !auth.Check(hash, c.Form(field)) {
		return wrong, nil
	}
	a.Guard.PassedUser(c)
	return "", nil
}

func (a *Account) password(c *web.Context) error {
	errs := map[string]string{}
	wrong, err := a.checkPassword(c, "current", "Password sekarang salah.")
	if err != nil {
		return err
	}
	if wrong != "" {
		errs["current"] = wrong
	}
	next := c.Request.PostFormValue("password")
	if len([]rune(next)) < a.MinPassword {
		errs["password"] = fmt.Sprintf("Minimal %d karakter.", a.MinPassword)
	} else if len(next) > auth.MaxPassword {
		errs["password"] = fmt.Sprintf("Terlalu panjang, paling banyak %d karakter.", auth.MaxPassword)
	}
	if next != c.Request.PostFormValue("again") {
		errs["again"] = "Tidak sama dengan password baru."
	}
	if len(errs) > 0 {
		return a.page(c, errs, nil)
	}
	id := auth.ID(c)
	if err := a.SavePassword(c.Context(), id, next); err != nil {
		return err
	}
	if err := a.onlyHere(c); err != nil {
		return err
	}
	a.panel.record(c, "password", "account", id)
	return a.done(c, "Password diganti. Perangkat lain sudah dikeluarkan.")
}

func (a *Account) enable(c *web.Context) error {
	if wrong, err := a.checkPassword(c, "pass", "Password salah."); err != nil {
		return err
	} else if wrong != "" {
		return a.page(c, map[string]string{"two": wrong}, nil)
	}
	id := auth.ID(c)
	recovery, ok, err := auth.EnableTwoFactor(c.Context(), a.panel.App.DB, id, strings.TrimSpace(c.Form("code")))
	if err != nil {
		return err
	}
	if !ok {
		return a.page(c, map[string]string{"two": "Kode tidak cocok. Pastikan jam di HP otomatis, lalu coba kode berikutnya."}, nil)
	}
	if err := a.onlyHere(c); err != nil {
		return err
	}
	a.panel.record(c, "2fa-on", "account", id)
	return a.page(c, nil, recovery) // the only time the recovery codes are shown
}

func (a *Account) disable(c *web.Context) error {
	if wrong, err := a.checkPassword(c, "pass", "Password salah."); err != nil {
		return err
	} else if wrong != "" {
		return a.page(c, map[string]string{"two": wrong}, nil)
	}
	id := auth.ID(c)
	ok, err := auth.CheckTwoFactor(c.Context(), a.panel.App.DB, id, c.Form("code"))
	switch {
	case errors.Is(err, auth.ErrTwoFactorPaused):
		return a.page(c, map[string]string{"two": "Terlalu banyak kode salah. Coba lagi 15 menit lagi."}, nil)
	case err != nil:
		return err
	case !ok:
		return a.page(c, map[string]string{"two": "Kode salah atau sudah dipakai."}, nil)
	}
	if err := auth.DisableTwoFactor(c.Context(), a.panel.App.DB, id); err != nil {
		return err
	}
	if err := a.onlyHere(c); err != nil {
		return err
	}
	a.panel.record(c, "2fa-off", "account", id)
	return a.done(c, "Verifikasi dua langkah dimatikan.")
}

// onlyHere logs the user out everywhere else and gives this browser a fresh
// session. Without auth.Track only the session here is renewed.
func (a *Account) onlyHere(c *web.Context) error {
	id := auth.ID(c)
	if auth.Tracked(c) {
		if err := auth.LogoutEverywhere(c.Context(), a.panel.App.DB, id); err != nil {
			return err
		}
	}
	auth.Login(c, id)
	return nil
}

func (a *Account) done(c *web.Context, msg string) error {
	c.Session().Flash("panel_toast", msg)
	return c.Redirect(a.panel.cfg.Path + "/account")
}
