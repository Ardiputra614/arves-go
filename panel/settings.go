package panel

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/router"
	"github.com/Ardiputra614/arves-go/validate"
	"github.com/Ardiputra614/arves-go/web"
)

// Settings is a page of single values, such as the shop name and its logo,
// saved in the panel_settings table (see RegisterMigrations).
//
//	p.AddSettings(panel.Settings{Form: []*panel.Field{
//	    panel.TextInput("shop_name").Label("Nama toko").Required(),
//	    panel.ImageInput("shop_logo").Label("Logo"),
//	}})
//
// Read a value anywhere with panel.Setting. The field names are the keys, so
// keep them different between pages. Rules "<slug>.view" and "<slug>.update"
// are checked when they are defined.
type Settings struct {
	Slug  string // URL part; default "settings"
	Label string // default "Pengaturan"
	Icon  string // default "settings"
	Form  []*Field
	DB    *database.DB // default app.DB

	// Check looks at all values together before they are saved.
	Check func(ctx context.Context, values map[string]string) (validate.Errors, error)
	// Load and Store keep the values somewhere else than in panel_settings,
	// for an app that already has its own settings table. Set both.
	Load  func(ctx context.Context) (map[string]string, error)
	Store func(ctx context.Context, values map[string]string) error

	panel *Panel
}

// AddSettings registers a settings page. Call it before Mount.
func (p *Panel) AddSettings(s Settings) {
	if s.Slug == "" {
		s.Slug = "settings"
	}
	if s.Label == "" {
		s.Label = "Pengaturan"
	}
	if s.Icon == "" {
		s.Icon = "settings"
	}
	s.panel = p
	p.resources = append(p.resources, &s)
}

type setting struct {
	ID        int64     `db:"id"`
	Name      string    `db:"name"`
	Value     string    `db:"value"`
	UpdatedAt time.Time `db:"updated_at"`
}

// TableName is "panel_settings".
func (setting) TableName() string { return "panel_settings" }

// Setting returns a value saved on a settings page, or def when it was never
// saved. A field that was saved empty returns "".
func Setting(ctx context.Context, db *database.DB, name, def string) (string, error) {
	s, err := database.For[setting](db).Where("name", name).First(ctx)
	if database.IsNotFound(err) {
		return def, nil
	}
	if err != nil {
		return def, err
	}
	return s.Value, nil
}

// AllSettings returns every saved value by field name, for a page that needs
// several.
func AllSettings(ctx context.Context, db *database.DB) (map[string]string, error) {
	rows, err := database.For[setting](db).Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.Name] = r.Value
	}
	return out, nil
}

func (s *Settings) info() resInfo {
	return resInfo{Slug: s.Slug, Label: s.Label, Singular: s.Label, Icon: s.Icon, NoCreate: true}
}

func (s *Settings) mount(g *router.Router, _ *Panel) {
	g.Get("/"+s.Slug, s.show).Name("panel." + s.Slug)
	g.Post("/"+s.Slug, s.save)
}

func (s *Settings) db() *database.DB {
	if s.DB != nil {
		return s.DB
	}
	return s.panel.App.DB
}

func (s *Settings) load(ctx context.Context) (map[string]string, error) {
	if s.Load != nil {
		return s.Load(ctx)
	}
	return AllSettings(ctx, s.db())
}

func (s *Settings) can(c *web.Context, action string) error {
	if !allowed(c, s.Slug+"."+action) {
		return web.Abort(http.StatusForbidden, "you are not allowed to do this")
	}
	return nil
}

func (s *Settings) page(c *web.Context, values, errs map[string]string) error {
	if len(errs) > 0 {
		c.Status(http.StatusUnprocessableEntity)
	}
	return s.panel.page(c, "form", web.Map{
		"Title": s.Label, "Heading": s.Label, "Res": s.info(), "Base": "", "Action": s.panel.cfg.Path + "/" + s.Slug,
		"Fields": s.panel.fieldViews(s.Form, values, errs), "HasErrors": len(errs) > 0,
		"Upload": hasFiles(s.Form), "ReadOnly": !allowed(c, s.Slug+".update"),
	})
}

func (s *Settings) show(c *web.Context) error {
	if err := s.can(c, "view"); err != nil {
		return err
	}
	values, err := s.load(c.Context())
	if err != nil {
		return err
	}
	return s.page(c, values, nil)
}

func (s *Settings) save(c *web.Context) error {
	if err := s.can(c, "update"); err != nil {
		return err
	}
	ctx := c.Context()
	saved, err := s.load(ctx)
	if err != nil {
		return err
	}
	values, errs, err := readForm(c, s.Form, func(col string) string { return saved[col] })
	if err != nil {
		return err
	}
	if len(errs) == 0 && s.Check != nil {
		found, err := s.Check(ctx, values)
		if err != nil {
			return err
		}
		for col, msgs := range found {
			errs[col] = strings.Join(msgs, ", ")
		}
	}
	var stored []string
	if len(errs) == 0 {
		if stored, err = s.panel.storeFiles(c, s.Form, values, errs); err != nil {
			return err
		}
	}
	if len(errs) > 0 {
		return s.page(c, values, errs)
	}
	for _, f := range s.Form {
		v := strings.TrimSpace(values[f.Col])
		if f.kind == "money" {
			v = strings.ReplaceAll(v, ".", "")
		}
		values[f.Col] = v
	}
	if s.Store != nil {
		err = s.Store(ctx, values)
	} else {
		err = s.store(ctx, values)
	}
	if err != nil {
		s.panel.discard(stored)
		return err
	}
	for _, f := range s.Form {
		if f.delOld && saved[f.Col] != "" && saved[f.Col] != values[f.Col] {
			s.panel.discard([]string{saved[f.Col]})
		}
	}
	s.panel.record(c, "update", s.Slug, 0)
	if err := s.panel.changed(ctx); err != nil {
		return err
	}
	c.Session().Flash("panel_toast", s.Label+" disimpan")
	return c.Redirect(s.panel.cfg.Path + "/" + s.Slug)
}

func (s *Settings) store(ctx context.Context, values map[string]string) error {
	return s.db().Transaction(ctx, func(tx *database.DB) error {
		for _, f := range s.Form {
			row, err := database.For[setting](tx).Where("name", f.Col).First(ctx)
			if err != nil && !database.IsNotFound(err) {
				return err
			}
			row.Name, row.Value, row.UpdatedAt = f.Col, values[f.Col], time.Now().UTC()
			if row.ID == 0 {
				err = database.For[setting](tx).Create(ctx, &row)
			} else {
				err = database.For[setting](tx).Save(ctx, &row)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}
