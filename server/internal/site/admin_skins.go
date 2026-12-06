package site

import (
	"fmt"
	"net/http"
	"strings"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/store"
)

// The custom skins on the accounts page (SKINOWN): every account row shows
// the server's custom skins (AdminConfig.Skins) with Grant or Revoke. A grant puts the skin into the account's
// inventory, which is what shaper select offers it from; a revoke takes it out and ends a saved choice of it
// (accounts.SetSkinByID). Admins own every custom skin anyway, and a skin the operator made free is everyone's; the
// page says so beside the buttons. Each action is audited ("skin grant", "skin revoke").

// Skin is one of the server's custom skins on the admin page.
type Skin struct {
	Name      string // the skin's name, its identity (e.g. "kindra_ember")
	Title     string // its display name ("" = the name)
	CatalogID uint32
	Free      bool // the operator made it free for everyone (dgserver --skins-free)
}

// skinCell is one custom skin in an account's row.
type skinCell struct {
	Skin
	Granted bool
}

// fillSkins adds the custom skins to the rows: which of them each account holds.
func (s *Site) fillSkins(v *view, rows []accountRow) error {
	skins := s.adminSkins()
	if len(skins) == 0 {
		return nil
	}
	v.Admin.Skins, v.Admin.SkinsAllFree = skins, s.cfg.Admin.SkinsAllFree
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.UserID)
	}
	cat := make([]uint32, len(skins))
	for i, sk := range skins {
		cat[i] = sk.CatalogID
	}
	held, err := s.cfg.Store.ItemCounts(ids, cat)
	for i := range rows {
		for _, sk := range skins {
			rows[i].Skins = append(rows[i].Skins, skinCell{Skin: sk, Granted: held[rows[i].UserID][sk.CatalogID] > 0})
		}
	}
	return err
}

func (s *Site) adminSkins() []Skin {
	if s.cfg.Admin == nil {
		return nil
	}
	return s.cfg.Admin.Skins
}

// skinByName finds one of the server's custom skins by its name (any case).
func (s *Site) skinByName(name string) (Skin, bool) {
	name = strings.TrimSpace(name)
	for _, sk := range s.adminSkins() {
		if name != "" && strings.EqualFold(sk.Name, name) {
			return sk, true
		}
	}
	return Skin{}, false
}

func (sk Skin) label() string {
	if sk.Title == "" || sk.Title == sk.Name {
		return sk.Name
	}
	return fmt.Sprintf("%s %q", sk.Name, sk.Title)
}

// adminSetSkin is POST /admin/accounts/skin: id, skin (its name), do = grant | revoke.
func (s *Site) adminSetSkin(w http.ResponseWriter, r *http.Request, sess *adminSession, v *view) {
	q := r.PostFormValue("q")
	show := func(status int) { s.showAccounts(w, r, sess, v, status, q) }
	id, ok := formID(r, "id")
	do := r.PostFormValue("do")
	if !ok || (do != "grant" && do != "revoke") {
		s.refuseAction(w, r, sess, v, show, http.StatusBadRequest, "Choose an account and Grant or Revoke.")
		return
	}
	sk, ok := s.skinByName(r.PostFormValue("skin"))
	if !ok {
		s.refuseAction(w, r, sess, v, show, http.StatusBadRequest, "No such custom skin on this server.")
		return
	}
	grant := do == "grant"
	cred, changed, cleared, err := accounts.SetSkinByID(s.cfg.Store, id, sk.CatalogID, grant)
	if err != nil {
		s.refuseAction(w, r, sess, v, show, http.StatusBadRequest, "Not changed: "+err.Error()+".")
		return
	}
	detail := sk.label()
	if !changed {
		detail += " (no change: " + map[bool]string{true: "already granted", false: "not granted"}[grant] + ")"
	}
	if cleared > 0 {
		detail += fmt.Sprintf(", %d saved choice(s) ended", cleared)
	}
	s.audit(w, r, actor(sess, r), "skin "+do, accounts.AccountTarget(id, cred.Name), detail)
	title := sk.Title
	if title == "" {
		title = sk.Name
	}
	switch {
	case grant && changed:
		v.Done = fmt.Sprintf("Account %d %s owns %s now: shaper select offers it from the next game on.", id, cred.Name, title)
	case grant:
		v.Done = fmt.Sprintf("Account %d %s already owned %s.", id, cred.Name, title)
	case changed || cleared > 0:
		v.Done = fmt.Sprintf("Account %d %s no longer owns %s; its next shaper select starts on the default skin.", id,
			cred.Name, title)
	default:
		v.Done = fmt.Sprintf("Account %d %s didn't own %s.", id, cred.Name, title)
	}
	if !grant && (cred.Role == store.RoleAdmin || sk.Free || s.cfg.Admin.SkinsAllFree) {
		v.Done += " It still has it as an admin or because the skin is free for everyone."
	}
	show(http.StatusOK)
}
