package site

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/content"
	"dawngate/server/internal/economy"
	"dawngate/server/internal/store"
)

// The skin economy on the admin page:
//
//   - /admin/accounts/inventory?id=N: one account's Waypoints and Destiny, every cosmetic of the server (shaper skins,
//     ward skins, announcer packs, custom skins) with its state (default, sold with its price, held, withheld) and
//     whether and why the account owns it (the server's one ownership rule: a row, default, admin, free, always owned),
//     Grant, Revoke and Refund per item, a Waypoints adjustment with a reason, and the account's ledger (newest first,
//     paged).
//   - POST /admin/accounts/item (id, item = catalogID, do = grant | revoke | refund, reason optional): a grant writes the
//     item's inventory row and a ledger row admin; a held item (not for sale) reaches an account only this way. A revoke
//     removes the row with its ledger row and ends the saved choices the account no longer owns; a refund is a revoke
//     that pays back the price of the account's purchase row (not today's price), ledger kind refund, one transaction.
//     Refused: granting a default or withheld item, revoking or refunding an item the account owns only by rule (or not
//     at all), a refund without a purchase row.
//   - POST /admin/accounts/waypoints (id, amount signed, reason required): never below zero; a ledger row admin with
//     the reason as its note, in the balance's transaction.
//   - /admin/store: the effective table (state, price and where the state comes from), its notes, whether the economy
//     is on, the income's settings. Read-only.
//
// Every action is audited ("item grant", "item revoke", "item refund", "waypoints adjust"; target the account) and
// refused like the other admin actions (no audit line for a refusal). With the economy off every shipped cosmetic is
// default (the pages say so): only custom skins can be granted then.

// EconomyAdmin is the skin economy as the admin page sees it (AdminConfig.Economy; dgserver fills it from the Blaze
// server; nil = no inventory or store page).
type EconomyAdmin struct {
	Table   *economy.Table   // the effective table (economy.Off with the economy off)
	Content *content.Content // the server's items (custom skins included): the ledger's item names
	// Holder is the account as the ownership rule sees it (its rows, its role read from the store, the server's
	// custom-skin access). It reads the store: never call it inside a store transaction.
	Holder func(a store.Account) economy.Holder
	// Unowned are the keys of the account's saved choices of shipped cosmetics the holder doesn't own (called inside the
	// revoke's store transaction, with the holder's Items set to the account's rows as the revoke leaves them).
	Unowned func(a store.Account, h economy.Holder) []string
	// Given and Refunded tell a player who is online about Waypoints an admin gave or a refund paid back; called with the
	// account and the amount once the change is stored (nil = nobody is told).
	Given, Refunded func(user, n int64) bool
	// Income is the Waypoints income's settings in words (the start-up line's).
	Income string
}

// ledgerPage is how many ledger rows the inventory page shows at once.
const ledgerPage = 50

// econView is the inventory and store pages' data.
type econView struct {
	On       bool
	Describe string
	Account  *econAccount // the inventory page's account (nil on the store page, or none found)
	Items    []econItem
	Ledger   []ledgerRow
	Older    int64 // the ledger's next page (rows before this id; 0 = none)
	Notes    []string
	Income   string
	Version  string
}

type econAccount struct {
	UserID             int64
	Name               string
	Status             store.Status
	Admin, Deleted     bool
	Waypoints, Destiny uint32
}

type econItem struct {
	CatalogID                      uint32
	Name, Title, Type, Shaper      string
	State, Price, Source           string
	Owned                          string // the rule's answer ("owned (default)", "not owned", ...)
	Row                            uint32 // the inventory row's count (0 = none)
	CanGrant, CanRevoke, CanRefund bool
	Paid                           string // a refund's amount ("750 Waypoints")
}

type ledgerRow struct {
	Time, Kind, Currency, Change, Item, Ref, Note string
	Balance                                       int64
}

func (s *Site) econ() *EconomyAdmin {
	if s.cfg.Admin == nil {
		return nil
	}
	return s.cfg.Admin.Economy
}

// itemType is a cosmetic's kind for the pages.
func itemType(it content.Item) string {
	switch {
	case it.Custom:
		return "custom skin"
	case it.ItemType == content.ItemShaperSkin:
		return "shaper skin"
	case it.ItemType == content.ItemWardSkin:
		return "ward skin"
	case it.ItemType == content.ItemAnnouncerPack:
		return "announcer pack"
	}
	return it.Type
}

// itemLabel names an item in the audit log and the messages: its name, and its title when it has another one.
func itemLabel(it content.Item) string {
	if it.Title == "" || it.Title == it.Name {
		return it.Name
	}
	return fmt.Sprintf("%s %q", it.Name, it.Title)
}

func itemTitle(it content.Item) string {
	if it.Title != "" {
		return it.Title
	}
	return it.Name
}

// stateText is an entry's state with its price ("sold, 750 Waypoints").
func stateText(e economy.Entry) string {
	if e.State == economy.Sold {
		return fmt.Sprintf("sold, %d Waypoints", e.Price)
	}
	return e.State.String()
}

func entryItem(e economy.Entry) econItem {
	it := e.Item
	ei := econItem{CatalogID: it.CatalogID, Name: it.Name, Title: it.Title, Type: itemType(it),
		Shaper: strings.TrimPrefix(it.Shaper, "PC_"), State: e.State.String(), Source: e.Source}
	if e.State == economy.Sold {
		ei.Price = fmt.Sprintf("%d", e.Price)
	}
	return ei
}

// ---- the store page ----

func (s *Site) adminStore(w http.ResponseWriter, r *http.Request, sess *adminSession, v *view) {
	v.Title = "Store"
	ec := s.econ()
	if ec == nil {
		v.Error = "This server has no item content: no store."
		s.adminRender(w, r, http.StatusNotFound, "admin_store", v)
		return
	}
	t := ev(v, ec)
	for _, e := range ec.Table.Entries() {
		t.Items = append(t.Items, entryItem(e))
	}
	t.Notes, t.Income, t.Version = ec.Table.Notes(), ec.Income, ec.Table.Version()
	s.adminRender(w, r, http.StatusOK, "admin_store", v)
}

func ev(v *view, ec *EconomyAdmin) *econView {
	v.Admin.Econ = &econView{On: ec.Table.On(), Describe: ec.Table.Describe()}
	return v.Admin.Econ
}

// ---- the inventory page ----

func (s *Site) adminInventory(w http.ResponseWriter, r *http.Request, sess *adminSession, v *view) {
	q := r.URL.Query()
	id, err := strconv.ParseInt(strings.TrimSpace(q.Get("id")), 10, 64)
	if err != nil || id <= 0 {
		v.Title, v.Error = "Inventory", "Choose an account (its number)."
		s.adminRender(w, r, http.StatusBadRequest, "admin_inventory", v)
		return
	}
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	s.showInventory(w, r, v, http.StatusOK, id, before)
}

// showInventory renders an account's inventory page (status: the page's HTTP status; an unknown account is a 404).
func (s *Site) showInventory(w http.ResponseWriter, r *http.Request, v *view, status int, id, before int64) {
	v.Title = "Inventory"
	ec := s.econ()
	if ec == nil {
		if v.Error == "" {
			v.Error = "This server has no item content: no inventory."
		}
		s.adminRender(w, r, http.StatusNotFound, "admin_inventory", v)
		return
	}
	t := ev(v, ec)
	fail := func(code int, text string) {
		if v.Error == "" {
			v.Error = text
		}
		if status == http.StatusOK {
			status = code
		}
		s.adminRender(w, r, status, "admin_inventory", v)
	}
	cred, found, err := s.cfg.Store.CredentialsByID(id)
	if err != nil {
		fail(http.StatusInternalServerError, "The account store failed: "+err.Error())
		return
	}
	if !found {
		fail(http.StatusNotFound, fmt.Sprintf("There is no account %d.", id))
		return
	}
	a, ok := s.cfg.Store.Account(id)
	if !ok {
		fail(http.StatusInternalServerError, fmt.Sprintf("The account store has no account %d.", id))
		return
	}
	acc := &econAccount{UserID: id, Name: cred.Name, Status: cred.Status, Admin: cred.Role == store.RoleAdmin,
		Deleted: cred.Status == store.StatusDeleted, Waypoints: a.PC, Destiny: a.EC}
	t.Account = acc
	h := ec.Holder(a)
	for _, e := range ec.Table.Entries() {
		ei := entryItem(e)
		ei.Owned, ei.Row = ec.Table.Ownership(h, e.Item).String(), a.Items[e.Item.CatalogID]
		if !acc.Deleted {
			ei.CanGrant = ei.Row == 0 && (e.State == economy.Sold || e.State == economy.Held)
			ei.CanRevoke = ei.Row > 0
			if ei.Row > 0 {
				if p, ok := s.refundable(id, e.Item.CatalogID); ok {
					ei.CanRefund, ei.Paid = true, paidText(p)
				}
			}
		}
		t.Items = append(t.Items, ei)
	}
	rows, err := s.cfg.Store.Ledger(id, before, ledgerPage)
	if err != nil {
		fail(http.StatusInternalServerError, "The account store failed: "+err.Error())
		return
	}
	for _, e := range rows {
		t.Ledger = append(t.Ledger, s.ledgerRow(ec, e))
	}
	if len(rows) == ledgerPage {
		t.Older = rows[len(rows)-1].ID
	}
	s.adminRender(w, r, status, "admin_inventory", v)
}

// refundable is the account's purchase row of the item that a refund would pay back (false: none, or refunded).
func (s *Site) refundable(id int64, catalogID uint32) (store.LedgerEntry, bool) {
	p, found, err := s.cfg.Store.LastPurchase(id, catalogID)
	if err != nil || !found || p.Delta >= 0 {
		return p, false
	}
	done, err := s.cfg.Store.LedgerHas(id, store.LedgerRefund, store.RefundRef(p.ID))
	return p, err == nil && !done
}

func paidText(p store.LedgerEntry) string {
	return fmt.Sprintf("%d %s", -p.Delta, currencyName(p.Currency))
}

func currencyName(c store.Currency) string {
	switch c {
	case store.CurrencyWaypoints:
		return "Waypoints"
	case store.CurrencyDestiny:
		return "Destiny"
	}
	return string(c)
}

func (s *Site) ledgerRow(ec *EconomyAdmin, e store.LedgerEntry) ledgerRow {
	lr := ledgerRow{Time: e.Time.UTC().Format("2006-01-02 15:04:05"), Kind: string(e.Kind), Currency: string(e.Currency),
		Change: fmt.Sprintf("%+d", e.Delta), Balance: e.Balance, Ref: e.Ref, Note: e.Note}
	if e.CatalogID != 0 {
		if it, ok := ec.Content.Item(e.CatalogID); ok {
			lr.Item = itemTitle(it)
		} else {
			lr.Item = fmt.Sprintf("%#x", e.CatalogID)
		}
	}
	return lr
}

// ---- the actions ----

// econAction reads the account of an inventory action and returns the page to show afterwards; false: refused (the
// page is written).
func (s *Site) econAccount(w http.ResponseWriter, r *http.Request, sess *adminSession, v *view) (int64, *EconomyAdmin, func(int), bool) {
	id, ok := formID(r, "id")
	if !ok {
		show := func(status int) { s.showAccounts(w, r, sess, v, status, "") }
		s.refuseAction(w, r, sess, v, show, http.StatusBadRequest, "Choose an account.")
		return 0, nil, nil, false
	}
	show := func(status int) { s.showInventory(w, r, v, status, id, 0) }
	ec := s.econ()
	if ec == nil {
		s.refuseAction(w, r, sess, v, show, http.StatusNotFound, "This server has no item content.")
		return 0, nil, nil, false
	}
	return id, ec, show, true
}

// adminItem is POST /admin/accounts/item: id, item (a catalogID), do = grant | revoke | refund, reason (optional).
func (s *Site) adminItem(w http.ResponseWriter, r *http.Request, sess *adminSession, v *view) {
	id, ec, show, ok := s.econAccount(w, r, sess, v)
	if !ok {
		return
	}
	refuse := func(text string) { s.refuseAction(w, r, sess, v, show, http.StatusBadRequest, text) }
	do := r.PostFormValue("do")
	if do != "grant" && do != "revoke" && do != "refund" {
		refuse("Choose Grant, Revoke or Refund.")
		return
	}
	cid, err := strconv.ParseUint(strings.TrimSpace(r.PostFormValue("item")), 0, 32)
	e, known := ec.Table.Entry(uint32(cid))
	if err != nil || !known {
		refuse("No such skin, ward or announcer pack on this server.")
		return
	}
	it := e.Item
	cred, found, err := s.cfg.Store.CredentialsByID(id)
	switch {
	case err != nil:
		s.refuseAction(w, r, sess, v, show, http.StatusInternalServerError, "The account store failed: "+err.Error()+".")
		return
	case !found:
		refuse(fmt.Sprintf("Not changed: no account %d.", id))
		return
	case cred.Status == store.StatusDeleted:
		refuse("Not changed: " + accounts.ErrDeleted.Error() + ".")
		return
	}
	a, ok := s.cfg.Store.Account(id)
	if !ok {
		refuse(fmt.Sprintf("Not changed: no account %d.", id))
		return
	}
	h := ec.Holder(a)
	why := ec.Table.Ownership(h, it)
	name, title := cred.Name, itemTitle(it)
	if do == "grant" {
		switch e.State {
		case economy.Default:
			refuse(fmt.Sprintf("%s is default (%s): every account owns it, there is nothing to grant.", title, e.Source))
			return
		case economy.Withheld:
			refuse(fmt.Sprintf("%s is withheld (%s): no account can own it.", title, e.Source))
			return
		}
		if a.Items[it.CatalogID] > 0 {
			refuse(fmt.Sprintf("Account %d %s already holds %s.", id, name, title))
			return
		}
	} else if a.Items[it.CatalogID] == 0 {
		if why != economy.NotOwned {
			refuse(fmt.Sprintf("Account %d %s holds no %s of its own: it is %s by the server's rule, which a %s can't take.",
				id, name, title, why, do))
		} else {
			refuse(fmt.Sprintf("Account %d %s doesn't own %s.", id, name, title))
		}
		return
	}
	reason := cleanText(r.PostFormValue("reason"), 120)
	who := actor(sess, r)
	note := do + " on the admin page"
	if reason != "" {
		note += ": " + reason
	}
	ch := accounts.ItemChange{CatalogID: it.CatalogID, Note: note, Choices: func(a store.Account) []string {
		after := h
		after.Items = a.Items
		keys := ec.Unowned(a, after)
		if it.Custom && !ec.Table.Owns(after, it) { // a custom skin's saved choice (SKIN_0x<shaper> = it)
			value := strconv.FormatUint(uint64(it.CatalogID), 10)
			for k, v := range a.Settings {
				if strings.HasPrefix(strings.ToUpper(k), "SKIN_0X") && strings.TrimSpace(v) == value {
					keys = append(keys, k)
				}
			}
		}
		return keys
	}}
	detail := fmt.Sprintf("%s (%s)", itemLabel(it), stateText(e))
	var res accounts.ItemResult
	switch do {
	case "grant":
		_, err = accounts.GrantItemByID(s.cfg.Store, id, ch)
	case "revoke":
		_, res, err = accounts.RevokeItemByID(s.cfg.Store, id, ch)
	case "refund":
		_, res, err = accounts.RefundItemByID(s.cfg.Store, id, ch)
	}
	if err != nil {
		status := http.StatusBadRequest
		if !isRefusal(err) {
			status = http.StatusInternalServerError
		}
		s.refuseAction(w, r, sess, v, show, status, "Not changed: "+err.Error()+".")
		return
	}
	if res.Paid > 0 && res.Currency == store.CurrencyWaypoints && ec.Refunded != nil {
		ec.Refunded(id, res.Paid)
	}
	if res.Paid > 0 {
		detail += fmt.Sprintf(", %d %s back (purchase of %s), balance %d", res.Paid, res.Currency,
			res.Purchase.Time.UTC().Format("2006-01-02 15:04"), res.Balance)
	}
	if len(res.Ended) > 0 {
		detail += fmt.Sprintf(", %d saved choice(s) ended: %s", len(res.Ended), strings.Join(res.Ended, ", "))
	}
	if reason != "" {
		detail += ", reason: " + reason
	}
	s.audit(w, r, who, "item "+do, accounts.AccountTarget(id, name), detail)
	switch do {
	case "grant":
		v.Done = fmt.Sprintf("Account %d %s owns %s now (from its next login and shaper select on).", id, name, title)
	default:
		v.Done = fmt.Sprintf("Account %d %s no longer holds %s.", id, name, title)
		if res.Paid > 0 {
			v.Done += fmt.Sprintf(" It got its %d %s back (now %d).", res.Paid, currencyName(res.Currency), res.Balance)
		}
		if len(res.Ended) > 0 {
			v.Done += fmt.Sprintf(" %d saved choice(s) ended: its next shaper select starts on the default.", len(res.Ended))
		}
		a, _ := s.cfg.Store.Account(id)
		if still := ec.Table.Ownership(ec.Holder(a), it); still != economy.NotOwned {
			v.Done += fmt.Sprintf(" It still has it: %s.", still)
		}
	}
	show(http.StatusOK)
}

// isRefusal tells an action's refusal (the account's state) from a store failure.
func isRefusal(err error) bool {
	for _, e := range []error{accounts.ErrItemHeld, accounts.ErrItemNotHeld, accounts.ErrNoPurchase, accounts.ErrRefunded,
		accounts.ErrBelowZero, accounts.ErrBalanceLimit, accounts.ErrDeleted} {
		if errors.Is(err, e) {
			return true
		}
	}
	return strings.HasPrefix(err.Error(), "no account ")
}

// adminWaypoints is POST /admin/accounts/waypoints: id, amount (signed), reason (required).
func (s *Site) adminWaypoints(w http.ResponseWriter, r *http.Request, sess *adminSession, v *view) {
	id, ec, show, ok := s.econAccount(w, r, sess, v)
	if !ok {
		return
	}
	refuse := func(text string) { s.refuseAction(w, r, sess, v, show, http.StatusBadRequest, text) }
	delta, err := accounts.ParseAdjust(strings.TrimSpace(r.PostFormValue("amount")))
	if err != nil {
		refuse("Not changed: " + err.Error() + ".")
		return
	}
	reason := cleanText(r.PostFormValue("reason"), 120)
	if reason == "" {
		refuse("Not changed: give a reason (it goes into the ledger and the audit log).")
		return
	}
	cred, _, after, err := accounts.AdjustWaypointsByID(s.cfg.Store, id, delta, reason)
	if err != nil {
		status := http.StatusBadRequest
		if !isRefusal(err) {
			status = http.StatusInternalServerError
		}
		s.refuseAction(w, r, sess, v, show, status, "Not changed: "+err.Error()+".")
		return
	}
	if delta > 0 && ec.Given != nil {
		ec.Given(id, delta)
	}
	s.audit(w, r, actor(sess, r), "waypoints adjust", accounts.AccountTarget(id, cred.Name),
		fmt.Sprintf("%+d (%s), balance %d", delta, reason, after))
	v.Done = fmt.Sprintf("Account %d %s has %d Waypoints now (%+d). A player logged in sees it at its next return to the main menu.",
		id, cred.Name, after, delta)
	show(http.StatusOK)
}
