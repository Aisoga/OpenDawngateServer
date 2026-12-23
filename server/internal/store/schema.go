package store

import (
	"database/sql"
	"fmt"
	"time"
)

// A migration is one step of the database's schema (ADR-4). Migrations are applied in order, each in its own
// transaction together with its row in schema_version, so a database is always at one known version. A later package
// appends a step (e.g. the password hashes: ALTER TABLE accounts ADD COLUMN ...); a step is never changed once it
// has shipped, because databases out there already hold it.
type migration struct {
	version int
	note    string
	sql     string
}

// migrations is the schema's history. Version 1 holds everything accounts.json held (B5-B13b); versions 2 and 3 are
// the password hashes, account status and sign-up tables.
//
// Layout rules: one row per account in accounts (its scalar fields), one table per collection of an account, every
// child row keyed by user_id and removed with the account (ON DELETE CASCADE). Lists keep their order in a pos column.
// Times are RFC 3339 text with nanoseconds (as encoding/json wrote them), the uint64 bit fields are stored as their
// int64 bit patterns. A perk page's shapes are JSON in the store's own layout (PerkShape), since they are only ever
// read and written as a whole.
var migrations = []migration{
	{1, "accounts, personas and player content (PH1: everything accounts.json held)", `
CREATE TABLE counters (
	name  TEXT PRIMARY KEY,
	value INTEGER NOT NULL
);
CREATE TABLE accounts (
	user_id       INTEGER PRIMARY KEY,
	email         TEXT    NOT NULL,
	email_key     TEXT    NOT NULL UNIQUE,
	created       TEXT    NOT NULL,
	last_login    TEXT    NOT NULL,
	granted       INTEGER NOT NULL DEFAULT 0,
	level         INTEGER NOT NULL DEFAULT 1,
	xp            INTEGER NOT NULL DEFAULT 0,
	flags         INTEGER NOT NULL DEFAULT 0,
	avatar        INTEGER NOT NULL DEFAULT 0,
	ec            INTEGER NOT NULL DEFAULT 0,
	pc            INTEGER NOT NULL DEFAULT 0,
	cc            INTEGER NOT NULL DEFAULT 0,
	user_info     INTEGER NOT NULL DEFAULT 0,
	first_win_day TEXT    NOT NULL DEFAULT '',
	spent_ec      INTEGER NOT NULL DEFAULT 0,
	spent_pc      INTEGER NOT NULL DEFAULT 0,
	count_ec      INTEGER NOT NULL DEFAULT 0,
	count_pc      INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE personas (
	persona_id INTEGER PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES accounts(user_id) ON DELETE CASCADE,
	pos        INTEGER NOT NULL,
	name       TEXT    NOT NULL,
	name_key   TEXT    NOT NULL
);
CREATE INDEX personas_user ON personas(user_id);
CREATE INDEX personas_name ON personas(name_key);
CREATE TABLE items (
	user_id    INTEGER NOT NULL REFERENCES accounts(user_id) ON DELETE CASCADE,
	catalog_id INTEGER NOT NULL,
	count      INTEGER NOT NULL,
	PRIMARY KEY (user_id, catalog_id)
) WITHOUT ROWID;
CREATE TABLE settings (
	user_id INTEGER NOT NULL REFERENCES accounts(user_id) ON DELETE CASCADE,
	key     TEXT    NOT NULL,
	value   TEXT    NOT NULL,
	PRIMARY KEY (user_id, key)
) WITHOUT ROWID;
CREATE TABLE stats (
	user_id INTEGER NOT NULL REFERENCES accounts(user_id) ON DELETE CASCADE,
	grp     TEXT    NOT NULL,
	name    TEXT    NOT NULL,
	value   TEXT    NOT NULL,
	PRIMARY KEY (user_id, grp, name)
) WITHOUT ROWID;
CREATE TABLE perk_pages (
	user_id INTEGER NOT NULL REFERENCES accounts(user_id) ON DELETE CASCADE,
	pos     INTEGER NOT NULL,
	page_id INTEGER NOT NULL,
	name    TEXT    NOT NULL,
	version INTEGER NOT NULL,
	status  INTEGER NOT NULL,
	shapes  TEXT    NOT NULL DEFAULT '',
	PRIMARY KEY (user_id, pos)
) WITHOUT ROWID;
CREATE TABLE history_shapers (
	user_id    INTEGER NOT NULL REFERENCES accounts(user_id) ON DELETE CASCADE,
	catalog_id INTEGER NOT NULL,
	games      INTEGER NOT NULL,
	wins       INTEGER NOT NULL,
	PRIMARY KEY (user_id, catalog_id)
) WITHOUT ROWID;
CREATE TABLE history_days (
	user_id INTEGER NOT NULL REFERENCES accounts(user_id) ON DELETE CASCADE,
	pos     INTEGER NOT NULL,
	day     TEXT    NOT NULL,
	PRIMARY KEY (user_id, pos)
) WITHOUT ROWID;
CREATE TABLE history_day_shapers (
	user_id    INTEGER NOT NULL REFERENCES accounts(user_id) ON DELETE CASCADE,
	pos        INTEGER NOT NULL,
	catalog_id INTEGER NOT NULL,
	games      INTEGER NOT NULL,
	wins       INTEGER NOT NULL,
	kills      INTEGER NOT NULL,
	deaths     INTEGER NOT NULL,
	assists    INTEGER NOT NULL,
	creeps     INTEGER NOT NULL,
	gold       INTEGER NOT NULL,
	seconds    INTEGER NOT NULL,
	PRIMARY KEY (user_id, pos, catalog_id)
) WITHOUT ROWID;
CREATE TABLE history_day_roles (
	user_id INTEGER NOT NULL REFERENCES accounts(user_id) ON DELETE CASCADE,
	pos     INTEGER NOT NULL,
	role    INTEGER NOT NULL,
	games   INTEGER NOT NULL,
	wins    INTEGER NOT NULL,
	PRIMARY KEY (user_id, pos, role)
) WITHOUT ROWID;
CREATE TABLE list_members (
	user_id    INTEGER NOT NULL REFERENCES accounts(user_id) ON DELETE CASCADE,
	list       TEXT    NOT NULL,
	pos        INTEGER NOT NULL,
	persona_id INTEGER NOT NULL,
	name       TEXT    NOT NULL,
	added      TEXT    NOT NULL,
	PRIMARY KEY (user_id, list, pos)
) WITHOUT ROWID;
`},
	// the password check. password is the argon2id hash in the PHC string format (internal/accounts; "" = none
	// yet: an account of the earlier builds, which gets one at its next login under signup = open, otherwise from the
	// operator); status is Status (0 active, 1 disabled, 2 banned, 3 deleted).
	{2, "passwords and account status (PH2)", `
ALTER TABLE accounts ADD COLUMN password TEXT NOT NULL DEFAULT '';
ALTER TABLE accounts ADD COLUMN status INTEGER NOT NULL DEFAULT 0;
`},
	// sign-up. invites are the operator's invite codes (only the SHA-256 of a code is kept: the code itself is
	// shown once, when it is made); signups counts the accounts made per source address and UTC day, for the cap on
	// public addresses, and holds only the current day (older rows are dropped at the next sign-up).
	{3, "invite codes and sign-ups per address (PH2)", `
CREATE TABLE invites (
	id        INTEGER PRIMARY KEY,
	code_hash TEXT    NOT NULL UNIQUE,
	uses      INTEGER NOT NULL,
	used      INTEGER NOT NULL DEFAULT 0,
	created   TEXT    NOT NULL,
	expires   TEXT    NOT NULL DEFAULT '',
	revoked   INTEGER NOT NULL DEFAULT 0,
	note      TEXT    NOT NULL DEFAULT ''
);
CREATE TABLE signups (
	day   TEXT    NOT NULL,
	addr  TEXT    NOT NULL,
	count INTEGER NOT NULL,
	PRIMARY KEY (day, addr)
) WITHOUT ROWID;
`},
	// the admin page. role is Role (0 player, 1 admin: dgserver --make-admin); audit is the log of every admin
	// action and of the operator's account commands (never a password or an invite code); server_settings holds what
	// a running server changes and keeps across restarts (the sign-up mode set on the admin page).
	{4, "admin role, audit log and server settings (PH5)", `
ALTER TABLE accounts ADD COLUMN role INTEGER NOT NULL DEFAULT 0;
CREATE TABLE audit (
	id     INTEGER PRIMARY KEY,
	time   TEXT    NOT NULL,
	actor  TEXT    NOT NULL,
	source TEXT    NOT NULL,
	action TEXT    NOT NULL,
	target TEXT    NOT NULL DEFAULT '',
	detail TEXT    NOT NULL DEFAULT ''
);
CREATE TABLE server_settings (
	key     TEXT PRIMARY KEY,
	value   TEXT NOT NULL,
	changed TEXT NOT NULL
) WITHOUT ROWID;
`},
	// the Leaderboard's own counts (History.Ranked): the PvP and custom games and their wins, all time on the account
	// and per day of the history (the daily ranking). The profile's PlayerStats count every game, practice included,
	// and the history can't tell a practice game from another, so an older account starts at 0 here.
	{5, "the Leaderboard's games and wins (LBMIN)", `
ALTER TABLE accounts ADD COLUMN ranked_games INTEGER NOT NULL DEFAULT 0;
ALTER TABLE accounts ADD COLUMN ranked_wins INTEGER NOT NULL DEFAULT 0;
ALTER TABLE history_days ADD COLUMN ranked_games INTEGER NOT NULL DEFAULT 0;
ALTER TABLE history_days ADD COLUMN ranked_wins INTEGER NOT NULL DEFAULT 0;
`},
	// every finished match (M18, matches.go): its own id (Blaze game ids restart with each server start), how it ended,
	// the host's timeline as JSON ('' = none), and a row per seat. A seat's persona_id and user_id are NULL for a bot and
	// carry no foreign key: save() rewrites personas (DELETE + INSERT), and a match stays when an account goes. Names are
	// read from personas when a match is read. stats is a JSON object of integers, sources the host's JSON list ('' =
	// none).
	{6, "match history: every finished match and its seats (MHIST1)", `
CREATE TABLE matches (
	id          INTEGER PRIMARY KEY,
	game_id     INTEGER NOT NULL,
	kind        TEXT    NOT NULL,
	mode        TEXT    NOT NULL,
	level       TEXT    NOT NULL DEFAULT '',
	winner      INTEGER NOT NULL DEFAULT 0,
	reason      TEXT    NOT NULL DEFAULT '',
	started     TEXT    NOT NULL,
	ended       TEXT    NOT NULL,
	duration_ms INTEGER NOT NULL DEFAULT 0,
	timeline    TEXT    NOT NULL DEFAULT ''
);
CREATE TABLE match_seats (
	match_id   INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
	seat       INTEGER NOT NULL,
	persona_id INTEGER,
	user_id    INTEGER,
	team       INTEGER NOT NULL,
	bot        INTEGER NOT NULL DEFAULT 0,
	noun       INTEGER NOT NULL DEFAULT 0,
	role       INTEGER NOT NULL DEFAULT 0,
	won        INTEGER NOT NULL DEFAULT 0,
	left_match INTEGER NOT NULL DEFAULT 0,
	kills      INTEGER NOT NULL DEFAULT 0,
	deaths     INTEGER NOT NULL DEFAULT 0,
	assists    INTEGER NOT NULL DEFAULT 0,
	cs         INTEGER NOT NULL DEFAULT 0,
	gold       INTEGER NOT NULL DEFAULT 0,
	level      INTEGER NOT NULL DEFAULT 0,
	stats      TEXT    NOT NULL DEFAULT '{}',
	sources    TEXT    NOT NULL DEFAULT '',
	PRIMARY KEY (match_id, seat)
) WITHOUT ROWID;
CREATE INDEX match_seats_persona ON match_seats (persona_id, match_id DESC);
`},
	// the skill rating (History.Rating, internal/rating): Glicko-2's rating, RD and volatility with Glickman's start
	// values as defaults, its rated games and wins (the balanced PvP and custom games), and per history day the day's
	// rated games and wins and the rating before its first rated one (the daily ranking). dgserver seeds the values
	// once from the stored matches (the server setting rating_seed).
	{7, "the skill rating (RATING1)", `
ALTER TABLE accounts ADD COLUMN rating REAL NOT NULL DEFAULT 1500;
ALTER TABLE accounts ADD COLUMN rating_rd REAL NOT NULL DEFAULT 350;
ALTER TABLE accounts ADD COLUMN rating_vol REAL NOT NULL DEFAULT 0.06;
ALTER TABLE accounts ADD COLUMN rated_games INTEGER NOT NULL DEFAULT 0;
ALTER TABLE accounts ADD COLUMN rated_wins INTEGER NOT NULL DEFAULT 0;
ALTER TABLE history_days ADD COLUMN rated_games INTEGER NOT NULL DEFAULT 0;
ALTER TABLE history_days ADD COLUMN rated_wins INTEGER NOT NULL DEFAULT 0;
ALTER TABLE history_days ADD COLUMN rating_before REAL NOT NULL DEFAULT 0;
`},
	// the issue tracker (issues.go): one row per tracked guess about the original game (its player-facing text, kept
	// in step with the list the server carries; in_doc 0 = no longer listed), its state (open, or the verdict that
	// closed it), the players' claims on it (one per account and issue, stance 1 looks correct / 2 looks wrong; hidden
	// by an admin), each claim's YouTube videos (only the id and the start in seconds, -1 = none; at most 3), and the
	// API's tokens (only their SHA-256, never the token). A claim goes with its account (DeleteAccount, and the
	// foreign key) and its videos with the claim.
	{8, "the issue tracker (ISSUES1)", `
CREATE TABLE issues (
	id           TEXT    PRIMARY KEY,
	area         TEXT    NOT NULL DEFAULT '',
	title        TEXT    NOT NULL DEFAULT '',
	assumed      TEXT    NOT NULL DEFAULT '',
	look_for     TEXT    NOT NULL DEFAULT '',
	top          INTEGER NOT NULL DEFAULT 0,
	ord          INTEGER NOT NULL DEFAULT 0,
	in_doc       INTEGER NOT NULL DEFAULT 1,
	state        TEXT    NOT NULL DEFAULT 'open',
	verdict_note TEXT    NOT NULL DEFAULT '',
	closed_at    TEXT    NOT NULL DEFAULT '',
	closed_by    TEXT    NOT NULL DEFAULT '',
	updated      TEXT    NOT NULL
) WITHOUT ROWID;
CREATE TABLE issue_claims (
	id       INTEGER PRIMARY KEY,
	issue_id TEXT    NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
	user_id  INTEGER NOT NULL REFERENCES accounts(user_id) ON DELETE CASCADE,
	stance   INTEGER NOT NULL,
	note     TEXT    NOT NULL DEFAULT '',
	created  TEXT    NOT NULL,
	updated  TEXT    NOT NULL,
	hidden   INTEGER NOT NULL DEFAULT 0,
	UNIQUE (issue_id, user_id)
);
CREATE INDEX issue_claims_user ON issue_claims(user_id);
CREATE TABLE issue_videos (
	claim_id INTEGER NOT NULL REFERENCES issue_claims(id) ON DELETE CASCADE,
	pos      INTEGER NOT NULL,
	video_id TEXT    NOT NULL,
	seconds  INTEGER NOT NULL DEFAULT -1,
	PRIMARY KEY (claim_id, pos)
) WITHOUT ROWID;
CREATE TABLE api_tokens (
	id         INTEGER PRIMARY KEY,
	name       TEXT    NOT NULL,
	sha256     TEXT    NOT NULL UNIQUE,
	created    TEXT    NOT NULL,
	created_by TEXT    NOT NULL DEFAULT '',
	last_used  TEXT    NOT NULL DEFAULT '',
	revoked    INTEGER NOT NULL DEFAULT 0
);
`},
	// a custom game's match rules (RULES1, internal/rules): the combination as JSON, '' for the standard game
	{9, "the match rules (RULES1)", `
ALTER TABLE matches ADD COLUMN rules TEXT NOT NULL DEFAULT '';
`},
	// a rating per game type (M30, MMR1; internal/rating's ModeOf): the standard rating stays in the accounts' and
	// history days' columns (schema 7); the draft and custom ratings get a row per account and type once it has a
	// rated game of that type (History.ModeRatings), and a row per kept history day and type with rated games
	// (HistoryDay.ModeRated: the daily ranking). A match the custom game's admin made unrated is marked (never rated).
	// dgserver seeds the new types once from the stored matches (the server setting rating_seed_modes).
	{10, "a rating per game type (MMR1)", `
ALTER TABLE matches ADD COLUMN unrated INTEGER NOT NULL DEFAULT 0;
CREATE TABLE mode_ratings (
	user_id INTEGER NOT NULL REFERENCES accounts(user_id) ON DELETE CASCADE,
	mode    TEXT    NOT NULL,
	rating  REAL    NOT NULL,
	rd      REAL    NOT NULL,
	vol     REAL    NOT NULL,
	games   INTEGER NOT NULL DEFAULT 0,
	wins    INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (user_id, mode)
) WITHOUT ROWID;
CREATE INDEX mode_ratings_mode ON mode_ratings (mode, rating DESC);
CREATE TABLE mode_rating_days (
	user_id       INTEGER NOT NULL REFERENCES accounts(user_id) ON DELETE CASCADE,
	day           TEXT    NOT NULL,
	mode          TEXT    NOT NULL,
	rated_games   INTEGER NOT NULL DEFAULT 0,
	rated_wins    INTEGER NOT NULL DEFAULT 0,
	rating_before REAL    NOT NULL DEFAULT 0,
	PRIMARY KEY (user_id, day, mode)
) WITHOUT ROWID;
`},
	// the map's own rules a match played (M31, MAPRULES5; store.MapRules as JSON, '' for none): a game whose map's
	// kill race or time limit was played is never rated (internal/rating's Judge), but stays in every list (not unrated)
	{11, "the map's own rules (MAPRULES5)", `
ALTER TABLE matches ADD COLUMN map_rules TEXT NOT NULL DEFAULT '';
`},
	// a seat's items (M32, MITEMS1): the final inventory (a JSON list of 11 item asset ids by slot, 0 = empty) and the
	// purchases in match order (a JSON list of {ms, kind, id}), as the host's seatStats carried them; '' = none (an
	// older host, or an empty inventory). Read by Match only, as sources.
	{12, "a seat's final inventory and purchases (MITEMS1)", `
ALTER TABLE match_seats ADD COLUMN inventory TEXT NOT NULL DEFAULT '';
ALTER TABLE match_seats ADD COLUMN purchases TEXT NOT NULL DEFAULT '';
`},
	// an API token's scope (APISCOPE; TokenScope's String): "issues" (the issue routes), "accounts" (the login check
	// and an account's status) or "issues,accounts". Every token made before has both, as it could do everything.
	{13, "an API token's scope (APISCOPE)", `
ALTER TABLE api_tokens ADD COLUMN scope TEXT NOT NULL DEFAULT 'issues,accounts';
`},
	// the skin economy (M36, ECON3; ledger.go): the ledger, one row per change of an account's Waypoints, Destiny or a
	// cosmetic it holds (kind start, reward, purchase, admin, reset, refund; balance = after the row), written in the
	// same transaction as the change (Account.NewLedger). ref is the key of a change that must happen once (a game's
	// grant: the match; a reset: its epoch), NULL for the others; ledger_once refuses a second row with the same key
	// (ErrLedgerDone). The rows go with the account (the foreign key, and DeleteAccount). accounts.econ_epoch is the
	// economy reset an account has had (0 none; ECON7). A seat's earnings in its game (ECON9's "+N Waypoints"): NULL =
	// not recorded (a bot, an older server, a game before the economy).
	{14, "the skin economy's ledger, reset marker and a seat's earnings (ECON3)", `
CREATE TABLE ledger (
	id         INTEGER PRIMARY KEY,
	time       TEXT    NOT NULL,
	user_id    INTEGER NOT NULL REFERENCES accounts(user_id) ON DELETE CASCADE,
	kind       TEXT    NOT NULL,
	currency   TEXT    NOT NULL,
	delta      INTEGER NOT NULL,
	balance    INTEGER NOT NULL,
	catalog_id INTEGER NOT NULL DEFAULT 0,
	ref        TEXT,
	note       TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX ledger_user ON ledger (user_id, id DESC);
CREATE UNIQUE INDEX ledger_once ON ledger (user_id, kind, ref) WHERE ref IS NOT NULL;
ALTER TABLE accounts ADD COLUMN econ_epoch INTEGER NOT NULL DEFAULT 0;
ALTER TABLE match_seats ADD COLUMN earned_destiny INTEGER;
ALTER TABLE match_seats ADD COLUMN earned_waypoints INTEGER;
`},
	// the player's opt-out of the public website (M37, SITEACCOUNT; Account.HideName, SetPublicName): 1 = the display
	// name shows in the site's public JSON (the default, also for every account made before), 0 = a placeholder there
	// and the account is never found by its name. The game's own pages are not changed by it.
	{15, "the public name opt-out (SITEACCOUNT)", `
ALTER TABLE accounts ADD COLUMN public_name INTEGER NOT NULL DEFAULT 1;
`},
	// the launcher's kept logins (M38, LAUNCH5; logintokens.go): one row per "Stay logged in", holding only the SHA-256
	// of the token (never the token), when it was made and last used, and the label Start-Client gave it. Additive: a
	// new table, no existing row changes.
	{16, "the launcher's kept logins (LAUNCH5)", `
CREATE TABLE login_tokens (
	id        INTEGER PRIMARY KEY,
	user_id   INTEGER NOT NULL REFERENCES accounts(user_id) ON DELETE CASCADE,
	hash      BLOB    NOT NULL UNIQUE,
	created   TEXT    NOT NULL,
	last_used TEXT    NOT NULL,
	label     TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX login_tokens_user ON login_tokens (user_id, last_used);
`},
	// the mod a match was played with (M39, MOD4; store.ModRecord as JSON {id, title, version}, '' for none): rating's
	// Judge rates no such match in the Standard, Draft or Custom rating (rating.ReasonMod), and the id is what each
	// mod's own rating (MODRATE) reads later. Additive: every earlier match has none.
	{17, "the mod a match was played with (MOD4)", `
ALTER TABLE matches ADD COLUMN mod TEXT NOT NULL DEFAULT '';
`},
	// the players' own item sets for the shop (M46, ITEMSETS3; itemsets.go): a row per shaper and slot (1 to 5), the
	// shaper and the items by the content's names, groups the set's headings with their items as JSON ([{name, items}]).
	// marked = the set the shop opens with, at most one per shaper (the index). The rows go with the account (the foreign
	// key, and DeleteAccount). Additive: a new table, no existing row changes.
	{18, "the players' item sets (ITEMSETS3)", `
CREATE TABLE item_sets (
	user_id  INTEGER NOT NULL REFERENCES accounts(user_id) ON DELETE CASCADE,
	shaper   TEXT    NOT NULL,
	slot     INTEGER NOT NULL,
	name     TEXT    NOT NULL,
	marked   INTEGER NOT NULL DEFAULT 0,
	"groups" TEXT    NOT NULL,
	PRIMARY KEY (user_id, shaper, slot)
) WITHOUT ROWID;
CREATE UNIQUE INDEX item_sets_marked ON item_sets (user_id, shaper) WHERE marked = 1;
`},
	// who was new at a match's start, who agreed to the new-player rule and who didn't (M47; store.NewPlayers as JSON
	// {new, hidden, agreed, unanswered, unasked}, persona ids, '' for none). Additive: every earlier match has none.
	{19, "a match's new players and who agreed (M47)", `
ALTER TABLE matches ADD COLUMN new_players TEXT NOT NULL DEFAULT '';
`},
	// strikes and bans with an end (M47, NP6; strikes.go): one row per strike an admin gave (points 1 to 3, record_only
	// = it counts but bans nobody by itself, withdrawn and seen = '' until it is). accounts.ban_until is the end of a
	// ban, UTC in whole seconds ('' = none: every ban made before stays without an end), ban_strike the strike it came
	// from (0 = set by hand). Additive.
	{20, "strikes and bans with an end (NP6)", `
CREATE TABLE strikes (
	id           INTEGER PRIMARY KEY,
	user_id      INTEGER NOT NULL REFERENCES accounts(user_id) ON DELETE CASCADE,
	points       INTEGER NOT NULL,
	reason       TEXT    NOT NULL,
	match_id     INTEGER NOT NULL DEFAULT 0,
	given        TEXT    NOT NULL,
	given_by     TEXT    NOT NULL,
	record_only  INTEGER NOT NULL DEFAULT 0,
	withdrawn    TEXT    NOT NULL DEFAULT '',
	withdrawn_by TEXT    NOT NULL DEFAULT '',
	seen         TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX strikes_user ON strikes (user_id, id);
ALTER TABLE accounts ADD COLUMN ban_until TEXT NOT NULL DEFAULT '';
ALTER TABLE accounts ADD COLUMN ban_strike INTEGER NOT NULL DEFAULT 0;
`},
}

// SchemaVersion is the schema version this build writes (the last migration's).
func SchemaVersion() int { return migrations[len(migrations)-1].version }

// migrate brings db up to SchemaVersion. A database from a newer build (a version this one doesn't know) is refused,
// never changed.
func migrate(db *sql.DB, now time.Time) (from int, err error) {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_version (
	version INTEGER PRIMARY KEY,
	applied TEXT    NOT NULL,
	note    TEXT    NOT NULL
)`); err != nil {
		return 0, err
	}
	if err := db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_version`).Scan(&from); err != nil {
		return 0, err
	}
	if from > SchemaVersion() {
		return from, fmt.Errorf("schema version %d is newer than this dgserver's %d (made by a newer build; use that one)", from, SchemaVersion())
	}
	for _, m := range migrations {
		if m.version <= from {
			continue
		}
		tx, err := db.Begin()
		if err != nil {
			return from, err
		}
		if _, err := tx.Exec(m.sql); err != nil {
			tx.Rollback()
			return from, fmt.Errorf("migration %d: %v", m.version, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_version (version, applied, note) VALUES (?, ?, ?)`,
			m.version, now.UTC().Format(time.RFC3339), m.note); err != nil {
			tx.Rollback()
			return from, err
		}
		if err := tx.Commit(); err != nil {
			return from, err
		}
	}
	return from, nil
}
