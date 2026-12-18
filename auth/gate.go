package auth

import (
	"net/http"
	"sync"

	"github.com/Ardiputra614/arves-go/web"
)

// Rule decides whether the user may do something. subject is the thing acted
// on, such as a product, or nil.
type Rule func(c *web.Context, userID int64, subject any) bool

var (
	gateMu sync.RWMutex
	rules  = map[string]Rule{}
)

// Define adds a permission rule:
//
//	auth.Define("product.update", func(c *web.Context, uid int64, s any) bool {
//	    return s.(models.Product).OwnerID == uid
//	})
func Define(ability string, r Rule) {
	gateMu.Lock()
	rules[ability] = r
	gateMu.Unlock()
}

// Defined reports whether a rule exists for ability.
func Defined(ability string) bool {
	gateMu.RLock()
	defer gateMu.RUnlock()
	_, ok := rules[ability]
	return ok
}

// Can reports whether the logged-in user may do ability. Unknown abilities
// are refused, so a typo never opens access.
func Can(c *web.Context, ability string, subject any) bool {
	gateMu.RLock()
	r, ok := rules[ability]
	gateMu.RUnlock()
	uid := ID(c)
	return ok && uid != 0 && r(c, uid, subject)
}

// Authorize returns a 403 error when the user may not do ability.
func Authorize(c *web.Context, ability string, subject any) error {
	if !Can(c, ability, subject) {
		return web.Abort(http.StatusForbidden, "you are not allowed to do this")
	}
	return nil
}
