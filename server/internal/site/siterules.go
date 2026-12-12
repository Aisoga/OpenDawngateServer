package site

// "Check the rules" as JSON (SITERULES): the issue tracker's players' side (issues.go) for an operator's own pages on
// the website's origin, which call it with fetch() (credentials: 'same-origin'). On only with Config.Issues.
//
//	GET  /api/site/rules?filter=                   the list: the filters with their counts, the most important, the areas
//	GET  /api/site/rules/{id}?filter=              one issue: its texts, the tally, the claims best first, the own claim
//	POST /api/site/rules/{id}/claim                {stance, note, links: [{link, time}], filter?}   make or change the own claim
//	POST /api/site/rules/{id}/claim/delete         {filter?} (or empty)                              delete it
//
// Reading needs no login (the tracker is public): the answer says whether a player is logged in (loggedIn, player) and
// then carries the player's own stance and claim. The session is SITEACCOUNT's (/api/site/account/login, the cookie
// __Host-dg_player), used only for a request from this site (originOK; another site's request is answered as for a
// visitor). The POSTs pass SITEACCOUNT's guard (JSON only: 415; this site only: 403; the forms' per-address rate: 429),
// then need the session (401), and check a claim with the form's rule (checkClaim: issues.CheckNote, issues.ParseLink
// with the times, at most store.MaxClaimVideos links). The answers are {"ok": true, ...} or {"ok": false, "error":
// text, "fields": {field: text}} with the pages' texts. A claim's author shows by display name; one who opted out of
// names on the public site (store.Claim.NameHidden) is HiddenName to everyone but themselves (the admin side and the
// Bearer API keep the name). Answers are per viewer: never cached (the site's no-store).
//
// With the default pages off and a site folder (PagesOff, SiteDir) the old HTML pages give way to the operator's: GET
// /issues and /issues/{id} answer 303 to /rules and /rules/?id={id} (issuesToRules; /issues/login to /rules); the login
// form and the form posts under /issues are gone (a POST there is dgserver's 404 page).

import (
	"errors"
	"maps"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"dawngate/server/internal/issues"
	"dawngate/server/internal/store"
)

const rulesPrefix = sitePrefix + "rules"

// RulesPage is the operator's page the old /issues addresses send a player to (with PagesOff and a site folder).
const RulesPage = "/rules"

func (s *Site) siteRulesRoutes(m *http.ServeMux) {
	m.HandleFunc("GET "+rulesPrefix, s.rulesList)
	m.HandleFunc("GET "+rulesPrefix+"/{id}", s.rulesIssue)
	m.HandleFunc("POST "+rulesPrefix+"/{id}/claim", s.rulesClaim)
	m.HandleFunc("POST "+rulesPrefix+"/{id}/claim/delete", s.rulesClaimDelete)
	m.HandleFunc(rulesPrefix, s.rulesOther)
	m.HandleFunc(rulesPrefix+"/", s.rulesOther)
}

// rulesOther answers the paths and methods the routes don't take: 405 with Allow for a known path, else 404.
func (s *Site) rulesOther(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, rulesPrefix)
	parts := strings.Split(strings.TrimPrefix(rest, "/"), "/")
	allow := ""
	switch {
	case rest == "":
		allow = "GET, HEAD"
	case slices.Contains(parts, ""): // an empty segment: no route has one
	case len(parts) == 1:
		allow = "GET, HEAD"
	case len(parts) == 2 && parts[1] == "claim", len(parts) == 3 && parts[1] == "claim" && parts[2] == "delete":
		allow = "POST"
	}
	if allow != "" && !strings.Contains(allow, r.Method) {
		w.Header().Set("Allow", allow)
		accountFail(w, http.StatusMethodNotAllowed, "only "+allow, nil)
		return
	}
	accountFail(w, http.StatusNotFound, "no such request: GET /api/site/rules, GET /api/site/rules/{id}, "+
		"POST /api/site/rules/{id}/claim, POST /api/site/rules/{id}/claim/delete", nil)
}

// issuesToRules sends the old tracker pages to the operator's (/issues -> /rules, /issues/{id} -> /rules/?id={id}; a
// known filter is kept; an old link to the login form goes to /rules).
func (s *Site) issuesToRules(w http.ResponseWriter, r *http.Request) {
	q := url.Values{}
	if id := r.PathValue("id"); id != "" && id != "login" { // the old login form: the list (the site has its own login)
		q.Set("id", id)
	}
	if f := r.URL.Query().Get("filter"); f != "" && knownFilter(f) {
		q.Set("filter", f)
	}
	to := RulesPage
	if q.Has("id") {
		to += "/"
	}
	if len(q) > 0 {
		to += "?" + q.Encode()
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func knownFilter(id string) bool {
	for _, f := range issueFilters {
		if f.ID == id {
			return true
		}
	}
	return false
}

// ---- the answers ----

// RulesPlayer is the logged-in player (the own data only).
type RulesPlayer struct {
	LoginName   string `json:"loginName"`
	DisplayName string `json:"displayName"`
}

// RulesFilter is one of the list's filters with the number of issues it shows.
type RulesFilter struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

// RulesRow is an issue in the list (and the previous and next of an issue).
type RulesRow struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Area        string `json:"area"`
	Top         bool   `json:"top"`         // one of the most important
	Status      string `json:"status"`      // issues.Status (computed while open)
	StatusLabel string `json:"statusLabel"` // as the page names it
	Videos      int    `json:"videos"`      // the visible claims' video links
	Own         string `json:"own"`         // the player's own stance: correct, wrong, "" (none, or not logged in)
}

// RulesArea is an area's issues that aren't among the most important.
type RulesArea struct {
	Name string     `json:"name"`
	Rows []RulesRow `json:"rows"`
}

// rulesHead is every answer's start: whether a player is logged in, who, and the filter.
type rulesHead struct {
	OK       bool          `json:"ok"`
	LoggedIn bool          `json:"loggedIn"`
	Player   *RulesPlayer  `json:"player"` // null when not logged in
	Filter   string        `json:"filter"`
	Filters  []RulesFilter `json:"filters"`
}

// RulesList is GET /api/site/rules' answer: the filter's issues, the most important first, then each area's others.
type RulesList struct {
	rulesHead
	Shown int         `json:"shown"` // issues the filter shows
	Top   []RulesRow  `json:"top"`
	Areas []RulesArea `json:"areas"`
}

// RulesTally sums up an issue's visible claims (the page's weight bar).
type RulesTally struct {
	CorrectWeight int `json:"correctWeight"`
	WrongWeight   int `json:"wrongWeight"`
	CorrectPct    int `json:"correctPct"` // the bar's share of "looks correct" in steps of 5 (0 with no claims)
	WrongPct      int `json:"wrongPct"`
	CorrectClaims int `json:"correctClaims"`
	WrongClaims   int `json:"wrongClaims"`
	Videos        int `json:"videos"`
}

// RulesVerdict is a closed issue's verdict as players see it (not who gave it).
type RulesVerdict struct {
	Note string `json:"note"`
	At   string `json:"at"`
}

// RulesClaim is one claim as players see it.
type RulesClaim struct {
	Name    string     `json:"name"`   // the display name; HiddenName for one who hid theirs (not to themselves)
	Stance  string     `json:"stance"` // correct or wrong
	Note    string     `json:"note"`   // as typed: a page shows it as text, never as HTML or a link
	Videos  []APIVideo `json:"videos"`
	Weight  int        `json:"weight"` // 1 a note only, 2 a video, 3 a video with a timestamp
	Created string     `json:"created"`
	Updated string     `json:"updated"`
	Edited  bool       `json:"edited"`
	Own     bool       `json:"own"`    // the logged-in player's
	Hidden  bool       `json:"hidden"` // hidden by an admin: only its own player gets it, it doesn't count
}

// RulesIssue is one issue with its claims.
type RulesIssue struct {
	RulesRow
	Assumed  string        `json:"assumed"`
	LookFor  string        `json:"lookFor"`
	Open     bool          `json:"open"`   // takes claims (no verdict, still listed)
	Listed   bool          `json:"listed"` // false: no longer on the list (read-only)
	Verdict  *RulesVerdict `json:"verdict"`
	Tally    RulesTally    `json:"tally"`
	Claims   []RulesClaim  `json:"claims"`   // best evidence first; another player's hidden claim left out
	OwnClaim *RulesClaim   `json:"ownClaim"` // the player's own (also when hidden), null without
	Prev     *RulesRow     `json:"prev"`     // within the filter, in the list's order
	Next     *RulesRow     `json:"next"`
}

// RulesIssueAnswer is GET /api/site/rules/{id}'s answer, and the claim's and the deletion's (Done: saved, deleted).
type RulesIssueAnswer struct {
	rulesHead
	Done  string     `json:"done,omitempty"`
	Issue RulesIssue `json:"issue"`
}

func rulesRowOf(r store.IssueRow, viewer int64) RulesRow {
	st := issues.StatusOf(r)
	row := RulesRow{ID: r.ID, Title: r.Title, Area: r.Area, Top: r.Top, Status: string(st), StatusLabel: st.Label(),
		Videos: r.Correct.Videos + r.Wrong.Videos}
	if viewer != 0 {
		row.Own = stanceID(r.Own)
	}
	return row
}

// rulesViewer is the request's player session, only for a request from this site (nil: a visitor).
func (s *Site) rulesViewer(r *http.Request) *playerSession {
	if ok, _ := s.originOK(r); !ok {
		return nil
	}
	return s.playerSession(r)
}

func (s *Site) rulesHeadOf(sess *playerSession, rows []store.IssueRow, f issueFilter) rulesHead {
	h := rulesHead{OK: true, Filter: f.ID, Filters: []RulesFilter{}}
	if sess != nil {
		h.LoggedIn, h.Player = true, &RulesPlayer{LoginName: sess.name, DisplayName: sess.persona}
	}
	for _, x := range issueFilters {
		n := 0
		for _, r := range rows {
			if x.match(issues.StatusOf(r)) {
				n++
			}
		}
		h.Filters = append(h.Filters, RulesFilter{ID: x.ID, Label: x.Label, Count: n})
	}
	return h
}

// rulesQuery reads a GET's query: only filter, once; an unknown filter is refused (none = the default). false = it
// answered already.
func rulesQuery(w http.ResponseWriter, r *http.Request) (issueFilter, bool) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		accountFail(w, http.StatusBadRequest, "The query can't be read.", nil)
		return issueFilter{}, false
	}
	for k, v := range q {
		if k != "filter" {
			accountFail(w, http.StatusBadRequest, "unknown parameter "+strconv.Quote(clip(k, 32)), nil)
			return issueFilter{}, false
		}
		if len(v) > 1 {
			accountFail(w, http.StatusBadRequest, "parameter filter given more than once", nil)
			return issueFilter{}, false
		}
	}
	return rulesFilter(w, q.Get("filter"))
}

// rulesFilter is a filter by its id ("" = the default); an unknown one is 400 with fields.filter.
func rulesFilter(w http.ResponseWriter, id string) (issueFilter, bool) {
	if id == "" {
		return issueFilters[0], true
	}
	if knownFilter(id) {
		return filterOf(id), true
	}
	ids := make([]string, len(issueFilters))
	for i, f := range issueFilters {
		ids[i] = f.ID
	}
	text := "Unknown filter: " + strings.Join(ids, ", ") + "."
	accountFail(w, http.StatusBadRequest, text, map[string]string{"filter": text})
	return issueFilter{}, false
}

// rulesFailed answers a store failure (the cause in the request's log line).
func rulesFailed(w http.ResponseWriter, err error) {
	accountFail(w, http.StatusInternalServerError, "The server could not read the issues just now. Please try again later.", nil)
	noteFor(w, "the store: %v", err)
}

const rulesClosedText = "This issue is closed: its claims can't be changed any more."

// ---- the list ----

func (s *Site) rulesList(w http.ResponseWriter, r *http.Request) {
	f, ok := rulesQuery(w, r)
	if !ok {
		return
	}
	sess := s.rulesViewer(r)
	viewer := int64(0)
	if sess != nil {
		viewer = sess.userID
	}
	rows, err := s.cfg.Store.ListIssues(store.IssueFilter{Viewer: viewer})
	if err != nil {
		rulesFailed(w, err)
		return
	}
	out := RulesList{rulesHead: s.rulesHeadOf(sess, rows, f), Top: []RulesRow{}, Areas: []RulesArea{}}
	areaAt := map[string]int{}
	for _, row := range displayOrder(rows) {
		if !f.match(issues.StatusOf(row)) {
			continue
		}
		out.Shown++
		rv := rulesRowOf(row, viewer)
		if row.Top {
			out.Top = append(out.Top, rv)
			continue
		}
		i, ok := areaAt[row.Area]
		if !ok {
			i = len(out.Areas)
			areaAt[row.Area] = i
			out.Areas = append(out.Areas, RulesArea{Name: row.Area, Rows: []RulesRow{}})
		}
		out.Areas[i].Rows = append(out.Areas[i].Rows, rv)
	}
	writeJSON(w, http.StatusOK, out)
}

// ---- one issue ----

func (s *Site) rulesIssue(w http.ResponseWriter, r *http.Request) {
	f, ok := rulesQuery(w, r)
	if !ok {
		return
	}
	out, ok := s.rulesIssueAnswer(w, s.rulesViewer(r), r.PathValue("id"), f)
	if ok {
		writeJSON(w, http.StatusOK, out)
	}
}

// rulesIssueAnswer builds an issue's answer (false: it answered already: no such issue, or the store failed).
func (s *Site) rulesIssueAnswer(w http.ResponseWriter, sess *playerSession, id string, f issueFilter) (RulesIssueAnswer, bool) {
	viewer := int64(0)
	if sess != nil {
		viewer = sess.userID
	}
	d, found, err := s.cfg.Store.IssueDetail(id, viewer)
	if err != nil {
		rulesFailed(w, err)
		return RulesIssueAnswer{}, false
	}
	if !found {
		accountFail(w, http.StatusNotFound, "There is no such issue.", nil)
		return RulesIssueAnswer{}, false
	}
	rows, err := s.cfg.Store.ListIssues(store.IssueFilter{Viewer: viewer})
	if err != nil {
		rulesFailed(w, err)
		return RulesIssueAnswer{}, false
	}
	is := RulesIssue{RulesRow: rulesRowOf(d.IssueRow, viewer), Assumed: d.Assumed, LookFor: d.LookFor,
		Open: d.State == store.IssueOpen && d.InDoc, Listed: d.InDoc, Claims: []RulesClaim{}}
	if d.State.Verdict() {
		is.Verdict = &RulesVerdict{Note: d.VerdictNote, At: apiTime(d.ClosedAt)}
	}
	t := issues.TallyOf(d.IssueRow)
	is.Tally = RulesTally{CorrectWeight: t.Correct, WrongWeight: t.Wrong, CorrectClaims: d.Correct.Claims(),
		WrongClaims: d.Wrong.Claims(), Videos: t.Videos}
	if sum := t.Correct + t.Wrong; sum > 0 {
		is.Tally.CorrectPct = int(math.Round(float64(t.Correct)*20/float64(sum))) * 5
		is.Tally.WrongPct = 100 - is.Tally.CorrectPct
	}
	for _, c := range issues.BestFirst(d.Claims) {
		own := viewer != 0 && c.UserID == viewer
		if c.Hidden && !own { // a hidden claim: only its own player gets it (marked)
			continue
		}
		rc := rulesClaimOf(c, own)
		is.Claims = append(is.Claims, rc)
		if own {
			is.OwnClaim = &rc
		}
	}
	order := displayOrder(rows)
	at := -1
	for i, row := range order {
		if row.ID == d.ID {
			at = i
		}
	}
	if at >= 0 {
		for i := at - 1; i >= 0; i-- {
			if f.match(issues.StatusOf(order[i])) {
				p := rulesRowOf(order[i], viewer)
				is.Prev = &p
				break
			}
		}
		for i := at + 1; i < len(order); i++ {
			if f.match(issues.StatusOf(order[i])) {
				n := rulesRowOf(order[i], viewer)
				is.Next = &n
				break
			}
		}
	}
	return RulesIssueAnswer{rulesHead: s.rulesHeadOf(sess, rows, f), Issue: is}, true
}

func rulesClaimOf(c store.Claim, own bool) RulesClaim {
	rc := RulesClaim{Name: c.Persona, Stance: stanceID(c.Stance), Note: c.Note, Videos: []APIVideo{},
		Weight: issues.ClaimWeight(c), Created: apiTime(c.Created), Updated: apiTime(c.Updated),
		Edited: !c.Updated.Equal(c.Created), Own: own, Hidden: c.Hidden}
	switch {
	case c.NameHidden && !own:
		rc.Name = HiddenName
	case rc.Name == "":
		rc.Name = "A player"
	}
	for _, v := range issues.Videos(c) {
		rc.Videos = append(rc.Videos, APIVideo{URL: v.URL(), VideoID: v.ID, Seconds: v.Seconds, Timestamp: v.Timestamp()})
	}
	return rc
}

// ---- the claim ----

// RulesLink is one of a claim's videos as typed: a YouTube link and an optional time (1:23; it wins over the link's).
type RulesLink struct {
	Link string `json:"link"`
	Time string `json:"time"`
}

// RulesClaimRequest is POST /api/site/rules/{id}/claim's body.
type RulesClaimRequest struct {
	Stance string      `json:"stance"` // correct or wrong
	Note   string      `json:"note"`
	Links  []RulesLink `json:"links"`  // at most store.MaxClaimVideos; an empty one is skipped
	Filter string      `json:"filter"` // the answer's previous and next ("" = the default)
}

// rulesFilterBody is the deletion's body.
type rulesFilterBody struct {
	Filter string `json:"filter"`
}

// rulesAction starts a claim's POST: the guard (JSON, this site, the form rate), the body, the session (401), the
// filter (read into *filter with the body), then the issue (404). empty: the body may be empty. false = it answered
// already.
func (s *Site) rulesAction(w http.ResponseWriter, r *http.Request, body any, filter *string, empty bool) (
	sess *playerSession, f issueFilter, d store.IssueDetail, ok bool) {
	if !s.accountGuard(w, r, true) || !readJSON(w, r, body, empty) {
		return nil, f, d, false
	}
	if sess = s.playerSession(r); sess == nil {
		accountFail(w, http.StatusUnauthorized, "Not logged in.", nil)
		return nil, f, d, false
	}
	if f, ok = rulesFilter(w, *filter); !ok {
		return nil, f, d, false
	}
	d, found, err := s.cfg.Store.IssueDetail(r.PathValue("id"), sess.userID)
	if err != nil {
		rulesFailed(w, err)
		return nil, f, d, false
	}
	if !found {
		accountFail(w, http.StatusNotFound, "There is no such issue.", nil)
		return nil, f, d, false
	}
	return sess, f, d, true
}

// rulesClaim makes or changes the player's claim; a refused field is named in fields (stance, note, links, link1..3).
func (s *Site) rulesClaim(w http.ResponseWriter, r *http.Request) {
	var q RulesClaimRequest
	sess, f, d, ok := s.rulesAction(w, r, &q, &q.Filter, false)
	if !ok {
		return
	}
	if d.State != store.IssueOpen || !d.InDoc {
		accountFail(w, http.StatusConflict, rulesClosedText, nil)
		noteFor(w, "account %d: claim on %s refused: the issue is closed", sess.userID, d.ID)
		return
	}
	form := claimForm{Stance: q.Stance, Note: q.Note, Links: emptyLinks()}
	if len(q.Links) > len(form.Links) {
		text := "At most " + strconv.Itoa(len(form.Links)) + " videos."
		accountFail(w, http.StatusBadRequest, text, map[string]string{"links": text})
		noteFor(w, "account %d: claim on %s refused (%d links)", sess.userID, d.ID, len(q.Links))
		return
	}
	for i, l := range q.Links {
		form.Links[i].Link, form.Links[i].Time = l.Link, l.Time
	}
	stance, note, videos := checkClaim(&form)
	if len(form.Errors) > 0 {
		accountFail(w, http.StatusBadRequest, "Your claim isn't saved: see the marked fields.", form.Errors)
		noteFor(w, "account %d: claim on %s refused (%d field(s): %s)", sess.userID, d.ID, len(form.Errors),
			strings.Join(slices.Sorted(maps.Keys(form.Errors)), ", "))
		return
	}
	if _, err := s.cfg.Store.PutClaim(d.ID, sess.userID, stance, note, videos, s.cfg.Now()); err != nil {
		s.rulesClaimFailed(w, sess, d.ID, err)
		return
	}
	noteFor(w, "account %d: claim on %s saved (%s, %d video(s), a note of %d characters)", sess.userID, d.ID,
		stanceID(stance), len(videos), len([]rune(note)))
	s.rulesDone(w, sess, d.ID, f, "saved")
}

// rulesClaimDelete deletes the player's claim (none: no error); a closed issue is read-only (409).
func (s *Site) rulesClaimDelete(w http.ResponseWriter, r *http.Request) {
	var q rulesFilterBody
	sess, f, d, ok := s.rulesAction(w, r, &q, &q.Filter, true)
	if !ok {
		return
	}
	if err := s.cfg.Store.DeleteClaim(d.ID, sess.userID, s.cfg.Now()); err != nil && !errors.Is(err, store.ErrNoClaim) {
		s.rulesClaimFailed(w, sess, d.ID, err)
		return
	}
	noteFor(w, "account %d: claim on %s deleted", sess.userID, d.ID)
	s.rulesDone(w, sess, d.ID, f, "deleted")
}

// rulesDone answers a saved claim or a deletion with the issue as it is now.
func (s *Site) rulesDone(w http.ResponseWriter, sess *playerSession, id string, f issueFilter, done string) {
	out, ok := s.rulesIssueAnswer(w, sess, id, f)
	if !ok {
		return
	}
	out.Done = done
	writeJSON(w, http.StatusOK, out)
}

// rulesClaimFailed answers the store's refusal: a closed or withdrawn issue (closed between the check and the store's)
// 409, else 500.
func (s *Site) rulesClaimFailed(w http.ResponseWriter, sess *playerSession, id string, err error) {
	if errors.Is(err, store.ErrIssueClosed) || errors.Is(err, store.ErrIssueWithdrawn) || errors.Is(err, store.ErrNoIssue) {
		accountFail(w, http.StatusConflict, rulesClosedText, nil)
	} else {
		accountFail(w, http.StatusInternalServerError, "The server could not do this just now. Please try again later.", nil)
	}
	noteFor(w, "account %d: claim on %s refused: %v", sess.userID, id, err)
}
