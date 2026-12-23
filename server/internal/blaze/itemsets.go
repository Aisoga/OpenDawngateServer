package blaze

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"unicode/utf16"
	"unicode/utf8"

	"dawngate/server/internal/content"
	"dawngate/server/internal/store"
	"dawngate/server/internal/uichannel"
)

// The players' own item sets for the in-match shop (M46, ITEMSETS3;
// docs/development/ui-channel.md): a player keeps up to store.ItemSetSlots sets per shaper with the account and marks one
// as the one the shop opens with. The client's classes read and change them over the UI channel. Shapers and items go by
// the content's names ("PC_ShadowAssassin", "Basic_Life"), without the client's endings .Noun and .Item.
//
// CheckItemSet and ItemSetShaper are the rules and store/itemsets.go the rows; neither needs the channel.

// The item sets' UI channel calls and events.
const (
	CallItemSetsGet         = "itemsets.get"
	CallItemSetsSave        = "itemsets.save"
	CallItemSetsClear       = "itemsets.clear"
	CallItemSetsSetDefault  = "itemsets.setDefault"
	CallItemSetsRecommended = "itemsets.recommended"

	EventItemSetsState       = "itemsets.state"
	EventItemSetsDone        = "itemsets.done"
	EventItemSetsRecommended = "itemsets.recommended"
)

// What a set may hold (the user, 2026-12-22). Lengths are UTF-16 code units, as the client counts. A set's name has at
// most PageNameMax, as a loadout's.
const (
	ItemSetHeadings   = 5
	ItemSetHeadingMax = 18
	ItemSetItems      = 16
)

// One answer to itemsets.get: its lines together (itemsets.done among them) hold at most itemSetsAnswerBytes and are at
// most itemSetsAnswerEvents. uichannel ends a connection with 64 events waiting, and the class one that brings 256 KiB
// between two of its checks.
const (
	itemSetsAnswerBytes  = 96 << 10
	itemSetsAnswerEvents = 40
)

// Why a call was refused (itemsets.state's error.reason).
const (
	ItemSetBadShaper   = "shaper"   // not a shaper the server lists
	ItemSetBadSlot     = "slot"     // not a slot
	ItemSetBadName     = "name"     // the set's name
	ItemSetBadHeading  = "heading"  // a heading's text
	ItemSetBadHeadings = "headings" // more than ItemSetHeadings, or no list of them
	ItemSetBadItems    = "items"    // more than ItemSetItems, or no list of them
	ItemSetBadItem     = "item"     // not an item the standard shop sells
	ItemSetEmpty       = "empty"    // setDefault of a slot without a set
	ItemSetStore       = "store"    // the store failed
)

// ItemSetsState is EventItemSetsState's data: everything the player has for one shaper.
type ItemSetsState struct {
	Shaper string        `json:"shaper"`
	Marked int           `json:"marked"` // the slot the shop opens with, 0 = none
	Sets   []ItemSetView `json:"sets"`   // by slot
	Error  *ItemSetError `json:"error,omitempty"`
}

// ItemSetView is one set of ItemSetsState.
type ItemSetView struct {
	Slot   int                  `json:"slot"`
	Name   string               `json:"name"`
	Groups []store.ItemSetGroup `json:"groups"`
}

// ItemSetError says which slot's call was refused and why (ItemSetBadShaper ...).
type ItemSetError struct {
	Slot   int    `json:"slot"`
	Reason string `json:"reason"`
}

// ItemSetsDone is EventItemSetsDone's data: the shaper to go on from with itemsets.get's from, "" when all were sent.
type ItemSetsDone struct {
	Next string `json:"next"`
}

// ItemSetsRecommended is EventItemSetsRecommended's data: the game's recommended set of a shaper.
type ItemSetsRecommended struct {
	Shaper string               `json:"shaper"`
	Groups []store.ItemSetGroup `json:"groups"`
}

// ItemSetShaper tells whether a player can have item sets for this shaper: one the server lists (pageShapers).
func ItemSetShaper(c *content.Content, shaper string) bool {
	list, _ := pageShapers(c)
	return shaper != "" && slices.ContainsFunc(list, func(it content.Item) bool { return it.Shaper == shaper })
}

// CheckItemSet returns the set as stored (its texts without the spaces around them) and "" when it may be stored, else
// the reason (ItemSetBadShaper ...). A set without any item (NoItems) is none to store: the caller clears the slot.
func CheckItemSet(c *content.Content, set store.ItemSet) (store.ItemSet, string) {
	if !ItemSetShaper(c, set.Shaper) {
		return set, ItemSetBadShaper
	}
	if set.Slot < 1 || set.Slot > store.ItemSetSlots {
		return set, ItemSetBadSlot
	}
	name, ok := itemSetText(set.Name, PageNameMax)
	if !ok {
		return set, ItemSetBadName
	}
	if len(set.Groups) > ItemSetHeadings {
		return set, ItemSetBadHeadings
	}
	groups, items := make([]store.ItemSetGroup, len(set.Groups)), 0
	for i, g := range set.Groups {
		heading, ok := itemSetText(g.Name, ItemSetHeadingMax)
		if !ok {
			return set, ItemSetBadHeading
		}
		groups[i] = store.ItemSetGroup{Name: heading, Items: append([]string{}, g.Items...)}
		items += len(g.Items)
	}
	if items == 0 || items > ItemSetItems {
		return set, ItemSetBadItems
	}
	for _, g := range groups {
		for _, item := range g.Items {
			if !shopSells(c, item) {
				return set, ItemSetBadItem
			}
		}
	}
	set.Name, set.Groups = name, groups
	return set, ""
}

// NoItems tells whether a set's groups hold no item at all.
func NoItems(groups []store.ItemSetGroup) bool {
	return !slices.ContainsFunc(groups, func(g store.ItemSetGroup) bool { return len(g.Items) > 0 })
}

// itemSetText is a set's name or heading as stored, by the rule of loadout names (CheckPageName) and at most limit long,
// without the characters the movies read as markup (< and >) or as a reference into the game's texts (^).
func itemSetText(text string, limit int) (string, bool) {
	text, why := CheckPageName(text)
	return text, why == "" && len(utf16.Encode([]rune(text))) <= limit && !strings.ContainsAny(text, "<>^")
}

// shopSells tells whether the standard shop sells the item of exactly this name. The game's own shop list holds its two
// DEBUG items (cheat items), which no player sees there.
func shopSells(c *content.Content, item string) bool {
	it, ok := c.MatchItem(item)
	return ok && it.Name == item && !it.Cheat && slices.Contains(c.ItemShop, item)
}

// soldGroups are the groups with the items the standard shop sells (never null lists), so that a set as it was sent can
// always be saved again.
func soldGroups(c *content.Content, groups []store.ItemSetGroup) []store.ItemSetGroup {
	out := make([]store.ItemSetGroup, 0, len(groups))
	for _, g := range groups {
		items := []string{}
		for _, item := range g.Items {
			if shopSells(c, item) {
				items = append(items, item)
			}
		}
		out = append(out, store.ItemSetGroup{Name: g.Name, Items: items})
	}
	return out
}

// RecommendedGroups is the game's recommended set of a shaper (content.ItemBuild) as an item set's groups; none for a
// shaper without one.
func RecommendedGroups(c *content.Content, shaper string) []store.ItemSetGroup {
	var groups []store.ItemSetGroup
	if c != nil && shaper != "" {
		for _, b := range c.ItemBuilds {
			if b.Shaper == shaper {
				for _, cat := range b.Categories {
					groups = append(groups, store.ItemSetGroup{Name: cat.Title, Items: cat.Items})
				}
				break
			}
		}
	}
	return soldGroups(c, groups)
}

// itemSetsStateOf is itemsets.state of a shaper from its stored sets, by slot.
func itemSetsStateOf(c *content.Content, shaper string, sets []store.ItemSet) ItemSetsState {
	st := ItemSetsState{Shaper: shaper, Sets: []ItemSetView{}}
	for _, set := range sets {
		if set.Marked {
			st.Marked = set.Slot
		}
		st.Sets = append(st.Sets, ItemSetView{Slot: set.Slot, Name: set.Name, Groups: soldGroups(c, set.Groups)})
	}
	return st
}

// itemSetsAnswer is the answer to itemsets.get from a shaper on: the states of the shapers in sets (store.ItemSets'
// order) whose name isn't before from, as many as itemSetsAnswerBytes and itemSetsAnswerEvents allow, and the shaper the
// next call goes on from ("" = none left). At least one state fits always: a full set is under 2 KiB.
func itemSetsAnswer(c *content.Content, sets []store.ItemSet, from string) (states []ItemSetsState, next string) {
	size := eventSize(EventItemSetsDone, ItemSetsDone{Next: strings.Repeat("x", itemSetShaperMax)})
	for i := 0; i < len(sets); {
		shaper, first := sets[i].Shaper, i
		for i < len(sets) && sets[i].Shaper == shaper {
			i++
		}
		if shaper < from {
			continue
		}
		st := itemSetsStateOf(c, shaper, sets[first:i])
		size += eventSize(EventItemSetsState, st)
		if len(states) > 0 && (size > itemSetsAnswerBytes || len(states)+2 > itemSetsAnswerEvents) {
			return states, shaper
		}
		states = append(states, st)
	}
	return states, ""
}

// eventSize is the length of an event's line as uichannel sends it: JSON with everything beyond ASCII as \uXXXX.
func eventSize(event string, data any) int {
	b, err := json.Marshal(data)
	if err != nil {
		return 0
	}
	n := len(`{"event":"","data":}`) + 1 + len(event)
	for _, r := range string(b) {
		switch {
		case r < utf8.RuneSelf:
			n++
		case r > 0xFFFF:
			n += 12
		default:
			n += 6
		}
	}
	return n
}

// itemSetShaperMax is the longest shaper name of a call that its answer repeats when the server lists no such shaper.
const itemSetShaperMax = 64

// shaperEcho is the shaper an answer names for a call's: the name as it came when it could be one (letters, digits and
// _), else "".
func shaperEcho(shaper string) string {
	if len(shaper) > itemSetShaperMax {
		return ""
	}
	for _, r := range shaper {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_') {
			return ""
		}
	}
	return shaper
}

// itemSetArgs are a call's arguments, each read on its own so that a refusal can name it.
type itemSetArgs struct {
	Shaper json.RawMessage `json:"shaper"`
	Slot   json.RawMessage `json:"slot"`
	Name   json.RawMessage `json:"name"`
	Groups json.RawMessage `json:"groups"`
}

// readItemSetArgs reads a call's shaper and slot; an argument that is missing or no such value reads as "" or -1, which
// every check refuses.
func readItemSetArgs(args json.RawMessage) (a itemSetArgs, shaper string, slot int) {
	json.Unmarshal(args, &a) // what isn't an object leaves every argument missing
	var n *int
	if json.Unmarshal(a.Shaper, &shaper) != nil {
		shaper = ""
	}
	if json.Unmarshal(a.Slot, &n) != nil || n == nil {
		return a, shaper, -1
	}
	return a, shaper, *n
}

// readItemSetGroups reads itemsets.save's groups; why is the reason for what isn't a list of {name, items}. Numbers of
// headings and items are CheckItemSet's to judge.
func readItemSetGroups(raw json.RawMessage) (groups []store.ItemSetGroup, why string) {
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) != nil || list == nil {
		return nil, ItemSetBadHeadings
	}
	for _, r := range list {
		var g struct {
			Name  *string         `json:"name"`
			Items json.RawMessage `json:"items"`
		}
		if json.Unmarshal(r, &g) != nil || g.Name == nil {
			return nil, ItemSetBadHeading
		}
		var items []*string
		if len(g.Items) == 0 || g.Items[0] != '[' {
			return nil, ItemSetBadItems
		}
		if json.Unmarshal(g.Items, &items) != nil || slices.Contains(items, nil) {
			return nil, ItemSetBadItem
		}
		group := store.ItemSetGroup{Name: *g.Name, Items: make([]string, len(items))}
		for i, item := range items {
			group.Items[i] = *item
		}
		groups = append(groups, group)
	}
	return groups, ""
}

// itemSetCalls serves the item sets' calls. Its lock holds from a call's read or write of the store to its events, so a
// player's last itemsets.state is always the newest, whichever connections the calls came by.
type itemSetCalls struct {
	s  *Server
	mu sync.Mutex
}

// attachItemSets registers the item sets' calls. Nothing of them is in the greeting: a class asks when it needs them.
func (s *Server) attachItemSets(ui *uichannel.Server) {
	h := &itemSetCalls{s: s}
	ui.Handle(CallItemSetsGet, h.get)
	ui.Handle(CallItemSetsSave, h.save)
	ui.Handle(CallItemSetsClear, h.clear)
	ui.Handle(CallItemSetsSetDefault, h.setDefault)
	ui.Handle(CallItemSetsRecommended, h.recommended)
}

// account is the account behind a connection's persona.
func (h *itemSetCalls) account(user int64) (int64, error) {
	if h.s.Store == nil {
		return 0, errors.New("no account store")
	}
	id, ok, err := h.s.Store.UserOfPersona(user)
	if err == nil && !ok {
		err = errors.New("no account")
	}
	return id, err
}

// get is itemsets.get {from}: an itemsets.state per shaper with a saved set, from the shaper from on (left out: all), by
// the shapers' names, then itemsets.done with the shaper to go on from. Without an answer when the sets can't be read:
// itemsets.done would say that there are none.
func (h *itemSetCalls) get(user int64, args json.RawMessage) error {
	var a struct {
		From string `json:"from"`
	}
	if len(args) > 0 && json.Unmarshal(args, &a) != nil {
		return errors.New("from isn't a text")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	acct, err := h.account(user)
	if err != nil {
		return err
	}
	sets, err := h.s.Store.ItemSets(acct)
	if err != nil {
		return err
	}
	states, next := itemSetsAnswer(h.s.Content, sets, a.From)
	for _, st := range states {
		h.s.UI.Send(user, EventItemSetsState, st)
	}
	h.s.UI.Send(user, EventItemSetsDone, ItemSetsDone{Next: next})
	return nil
}

// answer sends the shaper's state to all the player's connections, with the refusal why ("" = none) of the slot's call.
// It returns the refusal for the log: a fixed code, nothing of the arguments.
func (h *itemSetCalls) answer(user int64, shaper string, slot int, why string) error {
	st := itemSetsStateOf(h.s.Content, shaperEcho(shaper), nil)
	acct, err := h.account(user)
	if err == nil && st.Shaper != "" {
		var sets []store.ItemSet
		if sets, err = h.s.Store.ItemSetsOf(acct, st.Shaper); err == nil {
			st = itemSetsStateOf(h.s.Content, st.Shaper, sets)
		}
	}
	if err != nil {
		why = ItemSetStore
	}
	if why != "" {
		st.Error = &ItemSetError{Slot: max(slot, 0), Reason: why}
	}
	h.s.UI.Send(user, EventItemSetsState, st)
	switch {
	case err != nil:
		return err
	case why != "":
		return errors.New("refused: " + why)
	}
	return nil
}

// change does a checked call's write and answers it; what is the log's word for it. A write that changed nothing isn't
// logged.
func (h *itemSetCalls) change(user int64, shaper string, slot int, what string, write func(acct int64) (bool, error)) error {
	acct, err := h.account(user)
	changed := false
	if err == nil {
		changed, err = write(acct)
	}
	if errors.Is(err, store.ErrNoItemSet) {
		return h.answer(user, shaper, slot, ItemSetEmpty)
	}
	if err != nil {
		h.answer(user, shaper, slot, ItemSetStore)
		return err
	}
	if changed {
		h.s.Log.Logf("blaze", "   item sets: player %d, %s slot %d %s", user, shaper, slot, what)
	}
	return h.answer(user, shaper, slot, "")
}

// save is itemsets.save {shaper, slot, name, groups}: the set is stored in the slot, its mark as it was; a set without
// any item clears the slot, whatever its texts.
func (h *itemSetCalls) save(user int64, args json.RawMessage) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	a, shaper, slot := readItemSetArgs(args)
	set := store.ItemSet{Shaper: shaper, Slot: slot}
	if why := h.slotRefusal(shaper, slot, 1); why != "" {
		return h.answer(user, shaper, slot, why)
	}
	var why string
	if set.Groups, why = readItemSetGroups(a.Groups); why != "" {
		return h.answer(user, shaper, slot, why)
	}
	if NoItems(set.Groups) {
		return h.clearSlot(user, shaper, slot)
	}
	if json.Unmarshal(a.Name, &set.Name) != nil {
		return h.answer(user, shaper, slot, ItemSetBadName)
	}
	if set, why = CheckItemSet(h.s.Content, set); why != "" {
		return h.answer(user, shaper, slot, why)
	}
	return h.change(user, shaper, slot, "saved", func(acct int64) (bool, error) { return h.s.Store.SaveItemSet(acct, set) })
}

// slotRefusal is why a call can't be about this shaper and slot (first: the lowest slot it takes), "" if it can.
func (h *itemSetCalls) slotRefusal(shaper string, slot, first int) string {
	switch {
	case !ItemSetShaper(h.s.Content, shaper):
		return ItemSetBadShaper
	case slot < first || slot > store.ItemSetSlots:
		return ItemSetBadSlot
	}
	return ""
}

// clear is itemsets.clear {shaper, slot}: the slot's set goes, its mark with it.
func (h *itemSetCalls) clear(user int64, args json.RawMessage) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, shaper, slot := readItemSetArgs(args)
	if why := h.slotRefusal(shaper, slot, 1); why != "" {
		return h.answer(user, shaper, slot, why)
	}
	return h.clearSlot(user, shaper, slot)
}

func (h *itemSetCalls) clearSlot(user int64, shaper string, slot int) error {
	return h.change(user, shaper, slot, "cleared", func(acct int64) (bool, error) {
		return h.s.Store.ClearItemSet(acct, shaper, slot)
	})
}

// setDefault is itemsets.setDefault {shaper, slot}: the slot's set is the one the shop opens with, 0 = none. A slot
// without a set is refused.
func (h *itemSetCalls) setDefault(user int64, args json.RawMessage) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, shaper, slot := readItemSetArgs(args)
	if why := h.slotRefusal(shaper, slot, 0); why != "" {
		return h.answer(user, shaper, slot, why)
	}
	return h.change(user, shaper, slot, "marked", func(acct int64) (bool, error) {
		return h.s.Store.MarkItemSet(acct, shaper, slot)
	})
}

// recommended is itemsets.recommended {shaper}: the game's recommended set of the shaper, without groups when the server
// lists no such shaper or the game has none for it.
func (h *itemSetCalls) recommended(user int64, args json.RawMessage) error {
	_, shaper, _ := readItemSetArgs(args)
	if !ItemSetShaper(h.s.Content, shaper) {
		h.s.UI.Send(user, EventItemSetsRecommended, ItemSetsRecommended{Shaper: shaperEcho(shaper), Groups: []store.ItemSetGroup{}})
		return errors.New("refused: " + ItemSetBadShaper)
	}
	h.s.UI.Send(user, EventItemSetsRecommended, ItemSetsRecommended{Shaper: shaper, Groups: RecommendedGroups(h.s.Content, shaper)})
	return nil
}
