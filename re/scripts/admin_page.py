"""Drive the website's admin page from a test: the live checks of a
lane session use it instead of a browser (the pages need no script; every form carries the site's CSRF token).

It logs in as an admin (an account given the role with dgserver --make-admin), then runs one action:

    status <login name> <active|disabled|banned>   set an account's status (searched by its login name)
    delete <login name>                            delete the account (the admin's delete, confirmed)
    matches                                        print the running matches
    end-match                                      wait until a match has a player "in the match", wait --after
                                                   seconds more, then end it (the host's abortGame); prints the page
    audit                                          print the audit log's newest entries
    grant <login name> <item> [--register]         the skin economy's Inventory page (ECON5): wait (up to --timeout)
                                                   until the account exists, then Grant it the item (a cosmetic's
                                                   name, e.g. a custom skin's package name: its catalogID is read
                                                   from the page), with --reason; prints the players online at the
                                                   grant (0: no client had logged in yet) and the item's row after
                                                   it. --register first registers the account on /signup as a player
                                                   would, with the same password as the admin's (--display its
                                                   display name)
    inventory <login name> [item ...]              print the account's Inventory page: its balances, the rows of
                                                   the named items (all without names) and the ledger's newest rows
    signup <open|invite|closed>                    set the sign-up mode
    notice <text>                                  send every player online the text (Message to all players,
                                                   confirmed); prints the page's answer; with --wait-online or
                                                   --wait-match first waits as status does
    token <name> [--scope both|issues|accounts]    make an API token on /admin/tokens (the scope: the issue
                                                   routes, the accounts' routes or both, the default) and
                                                   write it to --out (needed; the token is never printed)
    invite [uses] [days] [note]                    make an invite code (default 1 use, 14 days); prints
                                                   "code: <code>" and writes it to --out
    register <login name> [display name]           register on the public /signup form as a player would:
                                                   no admin login (--name not needed), the password from
                                                   --password/--password-file, the invite code from --code or
                                                   --code-file; exit 0 when the account was made

--wait-online N first waits until /status.json counts N players online, --wait-match until a match on
/admin/matches has a player "in the match", --wait-match-over until such a match was seen and is gone from the page
(its post-game over: the players are back in the main menu); each then waits --after seconds before the action
(status, delete, notice),
so a session can disable a player at the main menu or in a match (or send a notice there).

Every step is printed with the seconds since the start. The site's certificate is checked against --cafile (the lane's
<data>\\site\\site_selfsigned.pem), unless --insecure.

Usage:
    .venv\\Scripts\\python -I re\\scripts\\admin_page.py --base https://127.0.0.2:18402 --cafile <pem>
        --name admin1 --password-file <file> [--wait-site 60] status player1 disabled
    ... --wait-online 1 --after 10 status player1 banned          (a player at the main menu)
    ... --wait-match --after 30 status player1 disabled           (a player in a match)
    ... end-match [--after 20] [--timeout 300] [--reason "live check"]
    ... invite 1 1 "release check" --out <file>
    ... --wait-match --after 40 notice "Server update at 20:00 UTC"   (a notice seen in a match)
    ... --register --display player1 --reason "live check" grant player1@x.io kindra_swap
    ... inventory player1@x.io kindra_swap
    ... token reviewer --out <file outside the repository>
    ... token logins --scope accounts --out <file outside the repository>
    admin_page.py --base https://192.168.20.40 --cafile <pem> --password-file <file> --code-file <file> register player2 Player2
"""
import argparse
import html
import json
import http.cookiejar
import os
import re
import ssl
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

T0 = time.monotonic()
TOKEN_RE = re.compile(r'name="csrf" value="([^"]+)"')


def say(msg):
    print(f"[{time.monotonic() - T0:7.1f}] {msg}", flush=True)


class Site:
    def __init__(self, base, cafile, insecure):
        self.base = base.rstrip("/")
        ctx = ssl.create_default_context(cafile=cafile) if not insecure else ssl._create_unverified_context()
        if not insecure:
            ctx.check_hostname = True
        self.jar = http.cookiejar.CookieJar()
        self.opener = urllib.request.build_opener(urllib.request.HTTPSHandler(context=ctx),
                                                  urllib.request.HTTPCookieProcessor(self.jar))

    def request(self, path, fields=None):
        data = None
        if fields is not None:
            data = urllib.parse.urlencode(fields).encode()
        req = urllib.request.Request(self.base + path, data=data)
        try:
            with self.opener.open(req, timeout=30) as res:
                return res.status, res.read().decode("utf-8", "replace")
        except urllib.error.HTTPError as e:
            return e.code, e.read().decode("utf-8", "replace")

    def post(self, path, fields, form="/admin"):
        _, page = self.request(form)
        m = TOKEN_RE.search(page)
        if not m:
            raise SystemExit("no CSRF token on /admin")
        fields = dict(fields, csrf=html.unescape(m.group(1)))
        return self.request(path, fields)

    def wait(self, seconds):
        end = time.monotonic() + seconds
        while True:
            try:
                return self.request("/status.json")
            except (urllib.error.URLError, ConnectionError, OSError) as e:
                if time.monotonic() > end:
                    raise SystemExit(f"the site isn't up after {seconds} s: {e}")
                time.sleep(1)


def text(page):
    """The page's error/done lines, for the log."""
    out = []
    for cls in ("error", "done"):
        for m in re.finditer(r'<p class="%s"[^>]*>(.*?)</p>' % cls, page, re.S):
            out.append(f"{cls}: {html.unescape(m.group(1))}")
    return "; ".join(out) or "(no message)"


def find_account(site, name):
    """The account's id on the accounts page, or None."""
    _, page = site.request("/admin/accounts?" + urllib.parse.urlencode({"q": name}))
    for m in re.finditer(r"<td>(\d+)(?: <b>admin</b>)?(?: \(you\))?</td>\s*<td>([^<]+?)(?: <span|</td>)", page):
        if html.unescape(m.group(2)).strip().lower() == name.lower():
            return m.group(1)
    return None


def account_id(site, name):
    uid = find_account(site, name)
    if uid is None:
        raise SystemExit(f"no account {name!r} on the accounts page")
    return uid


INV_ROW_RE = re.compile(r'<tr><td title="([^"]+) \((\d+)\)">(.*?)</td>\s*<td>(.*?)</td><td>(.*?)</td><td>(.*?)</td>\s*'
                        r'<td>(.*?)</td>', re.S)


def inventory(site, uid):
    """The Inventory page's balances line and its cosmetics rows: (name, catalogID, title, kind, state, price, owned)."""
    code, page = site.request("/admin/accounts/inventory?" + urllib.parse.urlencode({"id": uid}))
    if code != 200:
        raise SystemExit(f"the Inventory page of account {uid}: {code} {text(page)}")
    m = re.search(r"Waypoints: <b>(\d+)</b>\. Destiny: <b>(\d+)</b>", page)
    head = f"Waypoints {m.group(1)}, Destiny {m.group(2)}" if m else "(no balances)"
    rows = [tuple(html.unescape(re.sub("<[^>]+>", "", g)).strip() for g in r.groups()) for r in INV_ROW_RE.finditer(page)]
    ledger = []
    for row in re.findall(r"<tr><td>(\d{4}-[^<]*)</td>(.*?)</tr>", page, re.S):
        cells = [row[0]] + [html.unescape(c).strip() for c in re.findall(r"<td>(.*?)</td>", row[1], re.S)]
        ledger.append(" | ".join(re.sub("<[^>]+>", "", c) for c in cells))
    return head, rows, ledger


def say_row(r):
    say(f"  {r[2]} ({r[0]}, {r[1]}): {r[3]}, {r[4]}, price {r[5] or '-'}, this account: {r[6]}")


def matches(site):
    _, page = site.request("/admin/matches")
    rows = []
    for row in re.findall(r"<tr><td>(\d+)<br>(.*?)</tr>", page, re.S):
        game, rest = row
        players = [html.unescape(p) for p in re.findall(r"([^<>]+ \(account \d+, team \d, [a-z ]+\))<br>", rest)]
        rows.append((int(game), re.sub(r"\s+", " ", html.unescape(re.sub("<[^>]+>", " ", rest))).strip(), players))
    return rows


def online(site):
    _, body = site.request("/status.json")
    try:
        return int(json.loads(body).get("playersOnline", 0))
    except (ValueError, AttributeError):
        return 0


def wait_for(site, what, check, timeout):
    """Polls check() every second until it is true (the --wait-online, --wait-match)."""
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        if check():
            say(f"{what}: yes")
            return True
        time.sleep(1)
    say(f"{what}: not within {timeout} s")
    return False


def main():
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--base", required=True)
    ap.add_argument("--cafile")
    ap.add_argument("--insecure", action="store_true")
    ap.add_argument("--name", help="the admin's login name (every action but register)")
    ap.add_argument("--password")
    ap.add_argument("--password-file")
    ap.add_argument("--wait-site", type=float, default=60)
    ap.add_argument("--after", type=float, default=20, help="end-match: seconds after a player is in the match")
    ap.add_argument("--timeout", type=float, default=300, help="end-match: give up after this long")
    ap.add_argument("--reason", default="")
    ap.add_argument("--wait-online", type=int, default=0, help="status/delete/notice: first wait until this many players are online")
    ap.add_argument("--wait-match", action="store_true", help="status/delete/notice: first wait until a match has a player in it")
    ap.add_argument("--wait-match-over", action="store_true",
                    help="status/delete/notice: first wait until a match with a player was seen and is gone again")
    ap.add_argument("--out", help="invite: write the code to this file; token: write the token to it")
    ap.add_argument("--scope", choices=["both", "issues", "accounts"],
                    help="token: what it may use (default: the page's default, both)")
    ap.add_argument("--code", default="", help="register: the invite code")
    ap.add_argument("--code-file", help="register: read the invite code from this file")
    ap.add_argument("--register", action="store_true", help="grant: first register the account on /signup")
    ap.add_argument("--display", default="", help="register, grant --register: the display name")
    ap.add_argument("action", choices=["status", "delete", "matches", "end-match", "audit", "signup", "invite", "register",
                                       "token", "notice", "grant", "inventory"])
    ap.add_argument("args", nargs="*")
    a = ap.parse_args()
    if not a.cafile and not a.insecure:
        ap.error("--cafile or --insecure")
    pw = a.password
    if a.password_file:
        with open(a.password_file, encoding="utf-8") as f:
            pw = f.read().strip()
    if not pw:
        ap.error("--password or --password-file")
    deadline = time.monotonic() + a.wait_site
    while a.cafile and not os.path.exists(a.cafile):  # the server makes it at its start
        if time.monotonic() > deadline:
            raise SystemExit(f"no {a.cafile} after {a.wait_site} s")
        time.sleep(1)
    site = Site(a.base, a.cafile, a.insecure)
    site.wait(max(deadline - time.monotonic(), 5))
    if a.action == "register":  # the player's own registration, no admin
        if not a.args:
            ap.error("register <login name> [display name]")
        invite = a.code
        if a.code_file:
            with open(a.code_file, encoding="utf-8") as f:
                invite = f.read().strip()
        fields = {"name": a.args[0], "display": a.args[1] if len(a.args) > 1 else a.display, "password": pw,
                  "password2": pw, "code": invite}
        code, page = site.post("/signup", fields, form="/signup")
        say(f"register {a.args[0]} on /signup{' with an invite code' if invite else ''}: {code} {text(page)}")
        return 0 if code == 200 else 1
    if not a.name:
        ap.error("--name (the admin's login name)")
    if a.action == "grant" and len(a.args) != 2:
        ap.error("grant <login name> <item>")
    if a.action == "grant" and a.register:  # the player's own registration (a site of its own: no admin cookie)
        reg = Site(a.base, a.cafile, a.insecure)
        fields = {"name": a.args[0], "display": a.display, "password": pw, "password2": pw, "code": ""}
        code, page = reg.post("/signup", fields, form="/signup")
        say(f"register {a.args[0]} on /signup (players online: {online(reg)}): {code} {text(page)}")
    code, page = site.post("/admin/login", {"name": a.name, "password": pw})
    say(f"admin login as {a.name}: {code} {text(page)}")
    if code != 200:
        return 1
    if a.action in ("grant", "inventory"):
        name = a.args[0] if a.args else ap.error(f"{a.action} <login name> ...")
        uid = find_account(site, name)
        end = time.monotonic() + a.timeout
        while uid is None and time.monotonic() < end:
            time.sleep(1)
            uid = find_account(site, name)
        if uid is None:
            say(f"no account {name!r} within {a.timeout} s")
            return 1
        head, rows, ledger = inventory(site, uid)
        want = [x.lower() for x in a.args[1:]]
        if a.action == "inventory":
            say(f"account {uid} {name}: {head}")
            for r in rows:
                if not want or r[0].lower() in want or r[2].lower() in want:
                    say_row(r)
            for line in ledger[:20]:
                say(f"  ledger: {line}")
            return 0
        row = next((r for r in rows if r[0].lower() == want[0] or r[2].lower() == want[0]), None)
        if row is None:
            say(f"no item {a.args[1]!r} on account {uid}'s Inventory page ({len(rows)} rows)")
            return 1
        say(f"account {uid} {name} before the grant: {head}")
        say_row(row)
        say(f"players online at the grant: {online(site)}")
        code, page = site.post("/admin/accounts/item", {"id": uid, "item": row[1], "do": "grant",
                                                         "reason": a.reason or "live check"})
        say(f"grant {row[0]} ({row[1]}) to account {uid} {name}: {code} {text(page)}")
        head, rows, ledger = inventory(site, uid)
        after = next((r for r in rows if r[1] == row[1]), None)
        say(f"account {uid} {name} after the grant: {head}")
        if after:
            say_row(after)
        for line in ledger[:3]:
            say(f"  ledger: {line}")
        return 0 if code == 200 and after and after[6].startswith("owned") else 1
    if a.action in ("status", "delete", "notice") and (a.wait_online or a.wait_match or a.wait_match_over):
        if a.wait_online and not wait_for(site, f"{a.wait_online} player(s) online",
                                          lambda: online(site) >= a.wait_online, a.timeout):
            return 1
        if (a.wait_match or a.wait_match_over) and not wait_for(site, "a match with a player in it", lambda: any(
                "in the match" in p for r in matches(site) for p in r[2]), a.timeout):
            return 1
        if a.wait_match_over:
            seen = {r[0] for r in matches(site) if any("in the match" in p for p in r[2])}
            if not wait_for(site, f"match(es) {sorted(seen)} gone from the page",
                            lambda: not seen & {r[0] for r in matches(site)}, a.timeout):
                return 1
        for game, info, _ in matches(site):
            say(f"match {game}: {info}")
        say(f"waiting {a.after} s")
        time.sleep(a.after)
    if a.action == "delete":
        name = a.args[0]
        uid = account_id(site, name)
        code, page = site.post("/admin/accounts/delete", {"id": uid, "confirm": "yes", "q": name})
        say(f"delete account {uid} {name}: {code} {text(page)}")
        return 0 if code == 200 else 1
    if a.action == "status":
        name, status = a.args
        uid = account_id(site, name)
        code, page = site.post("/admin/accounts/status", {"id": uid, "status": status, "q": name})
        say(f"status of account {uid} {name} -> {status}: {code} {text(page)}")
        if a.wait_match or a.wait_online or a.wait_match_over:  # what the page shows afterwards
            time.sleep(5)
            say(f"players online now: {online(site)}")
            for game, info, _ in matches(site):
                say(f"match {game} now: {info}")
        return 0 if code == 200 else 1
    if a.action == "notice":
        if len(a.args) != 1:
            ap.error("notice <text> (one argument; quote it)")
        code, page = site.post("/admin/notice", {"text": a.args[0], "confirm": "yes"})
        say(f"notice {a.args[0]!r}: {code} {text(page)}")
        return 0 if code == 200 else 1
    if a.action == "signup":
        code, page = site.post("/admin/signup", {"mode": a.args[0]})
        say(f"sign-up mode -> {a.args[0]}: {code} {text(page)}")
        return 0 if code == 200 else 1
    if a.action == "invite":
        uses = a.args[0] if a.args else "1"
        days = a.args[1] if len(a.args) > 1 else "14"
        note = a.args[2] if len(a.args) > 2 else ""
        code, page = site.post("/admin/invites", {"uses": uses, "days": days, "note": note})
        m = re.search(r'<p class="secret">([^<]+)</p>', page)
        say(f"invite ({uses} use(s), {days} day(s)): {code} {text(page)}")
        if code != 200 or not m:
            return 1
        inv = html.unescape(m.group(1)).strip()
        print(f"code: {inv}", flush=True)
        if a.out:
            with open(a.out, "w", encoding="utf-8") as f:
                f.write(inv + "\n")
        return 0
    if a.action == "token":
        if not a.out or len(a.args) != 1:
            ap.error("token <name> --out <file>")
        form = {"name": a.args[0]}
        if a.scope:
            form["scope"] = a.scope
        code, page = site.post("/admin/tokens", form)
        m = re.search(r'<p class="secret">([^<]+)</p>', page)
        say(f"token {a.args[0]!r}: {code} {text(page)}")
        if code != 200 or not m:
            return 1
        os.makedirs(os.path.dirname(os.path.abspath(a.out)), exist_ok=True)
        with open(a.out, "w", encoding="utf-8") as f:
            f.write(html.unescape(m.group(1)).strip() + "\n")
        say(f"token written to {a.out}")
        return 0
    if a.action == "matches":
        for game, info, players in matches(site):
            say(f"match {game}: {info}")
        return 0
    if a.action == "audit":
        _, page = site.request("/admin/audit")
        for row in re.findall(r"<tr><td>(\d{4}-.*?)</tr>", page, re.S):
            cells = [html.unescape(c) for c in re.findall(r"(?:^|<td>)([^<]*)</td>", row)]
            say(" | ".join(cells))
        return 0
    # end-match
    end = time.monotonic() + a.timeout
    seen = None
    while time.monotonic() < end:
        rows = [r for r in matches(site) if any("in the match" in p for p in r[2])]
        if rows:
            seen = rows[0]
            break
        time.sleep(2)
    if not seen:
        say("no match with a player in it")
        return 1
    say(f"match {seen[0]} has a player in it: {seen[1]}")
    time.sleep(a.after)
    for game, info, _ in matches(site):
        if game == seen[0]:
            say(f"match {game} before the end: {info}")
    code, page = site.post("/admin/matches/end", {"game": seen[0], "confirm": "yes", "reason": a.reason})
    say(f"end match {seen[0]}: {code} {text(page)}")
    for _ in range(15):
        time.sleep(1)
        if all(g != seen[0] for g, _, _ in matches(site)):
            say(f"match {seen[0]} is gone from the page")
            break
    return 0 if code == 200 else 1


if __name__ == "__main__":
    sys.exit(main())
