// The launcher's window: draws GET /api/state and sends the player's clicks as POST /api/<call>. The state comes by a
// long poll (the answer arrives when something changed), so the window follows Start-Client at once. Every call
// carries this run's token (handed over in the address's fragment). Texts from servers go in with textContent only.
"use strict";
(function () {
  var token = "";
  var m = /(?:^#|&)t=([0-9a-f]{64})/.exec(location.hash);
  if (m) {
    token = m[1];
    try { sessionStorage.setItem("dg-token", token); } catch (e) { /* no storage: the fragment stays */ }
    try { history.replaceState(null, "", location.pathname); } catch (e) { /* keep it */ }
  } else {
    try { token = sessionStorage.getItem("dg-token") || ""; } catch (e) { token = ""; }
  }

  var $ = function (id) { return document.getElementById(id); };
  var app = $("app");
  var state = null, mark = "", failures = 0, over = false, shown = false;

  // ---- the window (Start-Client's own: window.chrome.webview; a browser tab has none) ----
  var wv = window.chrome && window.chrome.webview;
  function post(msg) { if (wv) { try { wv.postMessage(msg); } catch (e) { /* the window is going */ } } }
  function fit() {
    var k = Math.min(window.innerWidth / 1280, window.innerHeight / 720);
    app.style.transform = "scale(" + k + ")";
    app.style.left = Math.max(0, (window.innerWidth - 1280 * k) / 2) + "px";
    app.style.top = Math.max(0, (window.innerHeight - 720 * k) / 2) + "px";
  }
  window.addEventListener("resize", fit);
  fit();
  if (!wv) { $("wmin").hidden = true; $("wclose").hidden = true; $("wquit").hidden = false; }
  $("strip").addEventListener("mousedown", function (e) {
    if (e.button === 0 && !e.target.closest("button")) post("drag");
  });
  $("wmin").addEventListener("click", function () { post("min"); });
  $("wclose").addEventListener("click", function () {
    // the first time the player is asked what this does; pressed again at the question, it just closes
    var set = state && state.settings;
    if (set && !set.close && state.state === "main" && openId !== "d-close") askClose();
    else post("close");
  });
  $("wquit").addEventListener("click", function () { call("/api/quit"); });
  document.addEventListener("contextmenu", function (e) { if (!e.target.closest(".in")) e.preventDefault(); });
  document.addEventListener("dragstart", function (e) { e.preventDefault(); });

  // ---- small tools ----
  function api(method, path, body) {
    var o = { method: method, headers: { "X-Dawngate-Launcher": token }, cache: "no-store", credentials: "omit" };
    if (body !== undefined) {
      o.headers["Content-Type"] = "application/json";
      o.body = JSON.stringify(body);
    }
    return fetch(path, o);
  }
  // call sends a call and answers {ok, error, ...}; the state follows by the poll
  function call(path, body) {
    return api("POST", path, body || {}).then(function (r) {
      return r.json().catch(function () { return { ok: false, error: "The launcher answered " + r.status + "." }; });
    }).catch(function () { return { ok: false, error: "The launcher doesn't answer." }; });
  }
  function el(tag, cls, text) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined && text !== null) e.textContent = String(text);
    return e;
  }
  function show(id, text) {
    var e = $(id);
    e.textContent = text || "";
    e.hidden = !text;
  }
  function fill(box, nodes) { box.replaceChildren.apply(box, nodes); }
  function fmtSize(n) {
    if (!n) return "";
    if (n >= 1073741824) return (n / 1073741824).toFixed(2) + " GB";
    if (n >= 1048576) return (n / 1048576).toFixed(1) + " MB";
    if (n >= 1024) return Math.round(n / 1024) + " KB";
    return n + " B";
  }
  function selected() {
    if (!state || !state.servers) return null;
    for (var i = 0; i < state.servers.length; i++) if (state.servers[i].tag === state.selected) return state.servers[i];
    return null;
  }
  function address(s) { return s.fixed ? "this PC" : s.address + (s.port && s.port !== 42128 ? ":" + s.port : ""); }
  function remember(key, value) { try { localStorage.setItem(key, value); } catch (e) { /* not kept */ } }
  function recall(key) { try { return localStorage.getItem(key) || ""; } catch (e) { return ""; } }

  // ---- the dialogs ----
  var openId = "";
  function openDialog(id, focus) {
    if (openId === "d-ask" && id !== "d-ask") sayNo(); // a question that gives way is a no
    ["d-login", "d-add", "d-key", "d-ask", "d-close", "d-set", "d-rules", "d-ban", "d-warn"].forEach(function (d) { $(d).hidden = d !== id; });
    $("veil").hidden = false;
    openId = id;
    if (focus) setTimeout(function () { $(focus).focus(); if ($(focus).select) $(focus).select(); }, 30);
  }
  function sayNo() { var no = askNo; askNo = null; if (no) no(); }
  function closeDialog() {
    var asked = openId === "d-ask";
    $("veil").hidden = true;
    openId = "";
    if (asked) sayNo();
    notices();
    if (state) renderQuestion(); // one that waited for a ban's or a warning's dialog
  }
  // a warning goes only with its OK
  $("veil").addEventListener("mousedown", function (e) { if (e.target === $("veil") && openId !== "d-warn") closeDialog(); });
  Array.prototype.forEach.call(document.querySelectorAll("[data-close]"), function (b) { b.addEventListener("click", closeDialog); });
  document.addEventListener("keydown", function (e) {
    if (e.key === "Escape" && openId && openId !== "d-warn") closeDialog();
    if (e.key === "Enter" && openId && e.target.tagName === "INPUT") {
      var go = { "d-login": "lgo", "d-add": "ago" }[openId];
      if (go && !$(go).disabled) $(go).click();
    }
    // Enter plays, unless something has the focus that Enter belongs to
    if (e.key === "Enter" && !e.repeat && !openId && !/^(INPUT|BUTTON|A)$/.test(e.target.tagName) &&
        state && !state.first && state.state === "main" && !$("play").disabled) $("play").click();
  });
  var askYes = null, askNo = null;
  function ask(title, text, yes, fn, no) {
    if (openId === "d-ask") closeDialog();
    $("qh").textContent = title;
    $("qtext").textContent = text;
    $("qyes").textContent = yes;
    askYes = fn;
    openDialog("d-ask", "qno");
    askNo = no || null;
  }
  $("qyes").addEventListener("click", function () { var fn = askYes; askYes = askNo = null; closeDialog(); if (fn) fn(); });
  // a question of Start-Client's (a call for players that needs the game restarted)
  var asked = "";
  function renderQuestion() {
    var q = state.question;
    if (!q || q.id === asked || openId === "d-ban" || openId === "d-warn") return; // after them: closeDialog
    asked = q.id;
    var answer = function (on) { return function () { call("/api/answer", { id: q.id, on: on }); }; };
    ask(q.title, q.text, q.yes, answer(true), answer(false));
  }

  // ---- the settings (Start-Client with its tray icon) ----
  function sendSet(change) {
    return call("/api/settings", change).then(function (r) { show("seterr", r.ok ? "" : r.error); return r; });
  }
  function openSettings() { show("seterr", ""); renderSettings(); openDialog("d-set", "setdone"); }
  function setSwitch(b, on) { b.classList.toggle("on", !!on); b.setAttribute("aria-pressed", on ? "true" : "false"); }
  function setLine(title, help, on, fn) {
    var row = el("div", "set"), text = el("div"), b = el("button", "sw");
    text.appendChild(el("b", "", title));
    text.appendChild(el("span", "", help || ""));
    b.setAttribute("aria-label", title);
    setSwitch(b, on);
    b.addEventListener("click", function () { fn(!on); });
    row.appendChild(text);
    row.appendChild(b);
    return row;
  }
  var setDrawn = "";
  function renderSettings() {
    var s = state && state.settings;
    $("wset").hidden = !s;
    if (!s || JSON.stringify(s) === setDrawn) return;
    setDrawn = JSON.stringify(s);
    Array.prototype.forEach.call($("setclose").children, function (b) { b.classList.toggle("on", b.dataset.v === s.close); });
    $("setautobox").hidden = s.autostart === undefined;
    setSwitch($("setauto"), s.autostart);
    setSwitch($("setnotes"), s.notifications);
    setSwitch($("setsound"), s.sound);
    $("setpaused").textContent = s.paused ? "Paused " + s.paused + "." : "";
    $("setmore").classList.toggle("off", !s.notifications);
    fill($("setkinds"), s.kinds.map(function (k) {
      return setLine(k.label, k.help, k.on, function (on) { sendSet({ kind: { id: k.id, on: on } }); });
    }));
    fill($("setservers"), s.servers.map(function (v) {
      return setLine("Notifications from " + v.name, v.on ? v.line : "", v.on, function (on) { sendSet({ server: { tag: v.tag, on: on } }); });
    }));
    $("setpause").textContent = s.paused ? "Resume" : "Pause for an hour";
    $("setpause2").hidden = !!s.paused;
    $("setpause").disabled = $("setpause2").disabled = !s.notifications;
  }
  $("wset").addEventListener("click", function () { if (openId === "d-set") closeDialog(); else openSettings(); });
  $("setclose").addEventListener("click", function (e) { if (e.target.dataset.v) sendSet({ close: e.target.dataset.v }); });
  $("setauto").addEventListener("click", function () { sendSet({ autostart: !state.settings.autostart }); });
  $("setnotes").addEventListener("click", function () { sendSet({ notifications: !state.settings.notifications }); });
  $("setsound").addEventListener("click", function () { sendSet({ sound: !state.settings.sound }); });
  $("setpause").addEventListener("click", function () { sendSet({ pause: state.settings.paused ? "off" : "hour" }); });
  $("setpause2").addEventListener("click", function () { sendSet({ pause: "tomorrow" }); });
  // the question at the first X, with the notifications a server sends: none comes that isn't ticked here or switched on
  function askClose() {
    fill($("xkinds"), state.settings.kinds.filter(function (k) { return k.calls; }).map(function (k) {
      var row = el("label", "check"), box = el("input");
      box.type = "checkbox";
      box.checked = k.on;
      box.dataset.kind = k.id;
      row.appendChild(box);
      row.appendChild(el("i"));
      row.appendChild(el("span", "", k.label));
      return row;
    }));
    openDialog("d-close", "xtray");
  }
  function closeFor(what) { // the answer at the first X: kept, then it closes
    var change = { close: what };
    if (what === "tray") {
      change.kinds = {};
      Array.prototype.forEach.call($("xkinds").querySelectorAll("input"), function (b) { change.kinds[b.dataset.kind] = b.checked; });
    }
    call("/api/settings", change).then(function () { closeDialog(); post("close"); });
  }
  $("xtray").addEventListener("click", function () { closeFor("tray"); });
  $("xquit").addEventListener("click", function () { closeFor("quit"); });
  var showSent = false;
  function renderShow() { // the icon's menu asked for the settings
    if (!state.show) { showSent = false; return; }
    if (showSent) return;
    showSent = true;
    if (state.show === "settings" && state.settings) openSettings();
    call("/api/shown");
  }

  // ---- the server's rules, a ban, a warning ----
  // ruleNodes makes the rules' text into nodes: "# Heading" lines, paragraphs with an empty line between them, **bold**
  // inside them. Everything else is the server's words as text, whatever they look like.
  function ruleNodes(text) {
    var nodes = [], lines = [];
    function inline(e, s) {
      s.split(/\*\*(.+?)\*\*/).forEach(function (part, i) {
        if (part) e.appendChild(i % 2 ? el("b", "", part) : document.createTextNode(part));
      });
      return e;
    }
    function flush() {
      if (lines.length) nodes.push(inline(el("p"), lines.join(" ")));
      lines = [];
    }
    text.split(/\r\n|\r|\n/).forEach(function (line) {
      line = line.trim();
      if (line.indexOf("# ") === 0) { flush(); nodes.push(el("h3", "cap", line.slice(2).trim())); }
      else if (line) lines.push(line);
      else flush();
    });
    flush();
    return nodes;
  }
  var drawnRules = null;
  function renderRules(s) {
    $("srules").hidden = !(state.state === "main" && s && state.rules);
    if (openId !== "d-rules" || state.rules === drawnRules) return;
    if (!state.rules) { closeDialog(); return; }
    drawnRules = state.rules; // it changed while the dialog shows
    fill($("rtext"), ruleNodes(state.rules));
  }
  $("srules").addEventListener("click", function () {
    var s = selected();
    if (!s || !state.rules) return;
    $("rserver").textContent = s.name;
    drawnRules = state.rules;
    fill($("rtext"), ruleNodes(state.rules));
    openDialog("d-rules");
    $("rtext").scrollTop = 0;
  });

  function strikeText(n) { return n ? "This is strike " + n + " of 3." : ""; }
  function showBan(b) {
    var lead = [el("b", "", b.name)];
    if (b.until) lead.push(document.createTextNode(" can't play on " + b.server + " until "), el("b", "when", b.until), document.createTextNode("."));
    else lead.push(document.createTextNode(" is permanently banned from " + b.server + "."));
    fill($("blead"), lead);
    $("breason").textContent = b.reason;
    $("bwhy").hidden = !b.reason;
    show("bstrike", strikeText(b.strikes));
    openDialog("d-ban");
  }
  // notices opens the dialog of a ban or a warning the state tells of, once no other dialog is open: a ban once for each
  // answer of the server and again when its server is selected again, a warning until its OK
  var toldBans = {}, toldFor = "", fresh = false;
  function notices() {
    if (openId || over || !state || state.first) return;
    if (toldFor !== state.selected) { toldFor = state.selected; fresh = true; }
    if (state.ban && (!toldBans[state.ban.n] || (fresh && state.ban.blocks))) {
      toldBans[state.ban.n] = true;
      fresh = false;
      showBan(state.ban);
    } else if (state.warning && state.selected + " " + state.warning.id !== warnSent) {
      $("nserver").textContent = state.warning.server;
      $("nreason").textContent = state.warning.reason;
      $("nwhy").hidden = !state.warning.reason;
      show("nstrike", strikeText(state.warning.strikes));
      $("d-warn").dataset.tag = state.selected;
      $("d-warn").dataset.id = state.warning.id;
      openDialog("d-warn");
    }
  }
  var warnSent = ""; // "<server> <id>", confirmed here; Start-Client's state follows
  $("nok").addEventListener("click", function () {
    var d = $("d-warn").dataset;
    warnSent = d.tag + " " + d.id;
    closeDialog();
    call("/api/warning/seen", { tag: d.tag, warning: Number(d.id) });
  });

  // ---- the servers ----
  // the status of a server: [dot class, words]
  function status(s) {
    var words = {
      local: ["", "Ready"], starting: ["warn", "Starting"], failed: ["bad", "Didn't start"],
      ok: ["", "Online"], "new": ["warn", "New server key"], changed: ["bad", "Key changed"],
      unreachable: ["off", "Not reachable"], no_gateway: ["off", "No Dawngate server there"], unknown: ["off", "Not reachable"],
      error: ["off", "Not reachable"]
    };
    if (!s.status) return ["busy", "Checking"];
    if (s.status === "setup") return ["warn", "Setting up, " + s.ping_ms + " %"];
    return words[s.status] || ["off", s.status];
  }
  function versionText(s) {
    return s.name + " runs " + (s.version ? "version " + s.version : "another version") + ", this launcher is " + state.version + ". Both need the same version.";
  }
  function otherVersion(s) { return !s.fixed && (s.version_state === "other" || s.version_state === "unknown"); }
  function reachable(s) { return s.status === "ok" || s.status === "new" || s.status === "changed"; }

  var drawnServers = "";
  function renderServers(locked) {
    var key = JSON.stringify([state.servers, state.selected]);
    $("servers").parentNode.classList.toggle("locked", locked);
    if (key === drawnServers) return;
    drawnServers = key;
    fill($("servers"), state.servers.map(function (s) {
      var row = el("div", "srv" + (s.tag === state.selected ? " sel" : ""));
      row.tabIndex = 0;
      row.appendChild(el("b", "", s.name));
      var st = status(s), line = el("div", "st");
      line.appendChild(el("i", "dot" + (st[0] ? " " + st[0] : "")));
      line.appendChild(el("span", "", otherVersion(s) && reachable(s) ? "Other version" : st[1]));
      if (reachable(s)) line.appendChild(el("u", "", s.ping_ms + " ms"));
      row.appendChild(line);
      function pick() {
        if (s.tag === state.selected) return;
        state.selected = s.tag; // at once; Start-Client's answer follows
        state.rules = ""; state.ban = state.warning = null; // the other server's
        render();
        call("/api/select", { tag: s.tag });
      }
      row.addEventListener("click", pick);
      row.addEventListener("keydown", function (e) { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); pick(); } });
      return row;
    }));
  }

  // ---- the extensions that are installed (the mod editor, the map editor): one entry each under the servers ----
  // an icon's parts: a path, then its circles
  var toolIcons = {
    "mod-editor": ["M4 7h9M17 7h3M4 12h3M11 12h9M4 17h7M15 17h5", [15, 7], [9, 12], [13, 17]],
    "map-editor": ["M3.5 6.5l5.5-2 6 2 5.5-2v13l-5.5 2-6-2-5.5 2zM9 4.5v13M15 6.5v13"]
  };
  function toolIcon(id) {
    var ns = "http://www.w3.org/2000/svg", s = document.createElementNS(ns, "svg"), parts = toolIcons[id] || [];
    s.setAttribute("viewBox", "0 0 24 24");
    parts.forEach(function (p, i) {
      var e = document.createElementNS(ns, i ? "circle" : "path");
      if (i) { e.setAttribute("cx", p[0]); e.setAttribute("cy", p[1]); e.setAttribute("r", 2); }
      else e.setAttribute("d", p);
      s.appendChild(e);
    });
    return s;
  }
  var drawnTools = "[]";
  function renderTools() {
    var list = state.extensions || [], key = JSON.stringify(list);
    if (key === drawnTools) return;
    drawnTools = key;
    fill($("tools"), list.map(function (x) {
      var ok = x.state === "ok", b = el("button", "tool" + (ok ? "" : " old")), words = el("span");
      b.disabled = !ok; // made for another launcher: its line says which of the two needs an update
      b.appendChild(toolIcon(x.id));
      words.appendChild(el("b", "", x.title));
      words.appendChild(el("small", "", x.line));
      b.appendChild(words);
      b.addEventListener("click", function () {
        call("/api/extension/open", { id: x.id }).then(function (r) { if (!r.ok) { note(r.error, true); render(); } });
      });
      return b;
    }));
  }

  // the server's match host servers: how many are there now, and each region (a server that names none: nothing)
  var drawnHosts = "";
  function renderHosts(s) {
    var hosts = s && !s.fixed && reachable(s) && s.hosts ? s.hosts : [];
    var key = JSON.stringify(hosts);
    if (key === drawnHosts) return;
    drawnHosts = key;
    var box = $("shostr"), total = 0;
    box.textContent = "";
    hosts.forEach(function (h) {
      total += h.machines;
      var e = document.createElement("span");
      e.className = "region" + (h.machines ? "" : " away");
      e.textContent = h.name;
      if (h.machines !== 1) {
        var n = document.createElement("b");
        n.textContent = h.machines ? "\u00d7" + h.machines : "offline";
        e.appendChild(n);
      }
      box.appendChild(e);
    });
    $("shostn").textContent = !total ? "No match host server online" : total === 1 ? "1 match host server" : total + " match host servers";
    box.hidden = hosts.length < 2 && total > 0; // one region with its one or more machines: the number says it all
    $("shosts").hidden = !hosts.length;
  }

  function renderHero(s) {
    $("sname").textContent = s ? s.name : "No server";
    var st = s ? status(s) : ["off", ""];
    $("sdot").className = "dot" + (st[0] ? " " + st[0] : "");
    var words = [];
    if (s) {
      words.push(s.fixed ? "The server on this PC: practice against bots, no account" : st[1]);
      if (!s.fixed) words.push(address(s));
      if (reachable(s)) words.push(s.ping_ms + " ms");
      if (s.version && !s.fixed) words.push(s.version);
    }
    $("sstat").textContent = words.join("  ·  ");
    var chip = $("skey"), text = "", cls = "";
    if (s && !s.fixed) {
      if (otherVersion(s) && reachable(s)) { text = "Other version"; cls = "bad"; }
      else if (s.key === "changed") { text = "Key changed"; cls = "bad"; }
      else if (s.key === "ok") { text = "Key trusted"; cls = "ok"; }
      else if (s.key === "new") { text = "New key"; cls = "warn"; }
    }
    chip.textContent = text;
    chip.className = "chip" + (cls ? " " + cls : "");
    chip.hidden = !text;
    renderHosts(s);
    renderRules(s);
    var main = state.state === "main";
    $("sremove").hidden = !(main && s && !s.fixed);
    $("srefresh").hidden = !(main && s);
  }

  // ---- the content of the selected server ----
  var glyphs = {
    map: [["path", { d: "M3 6l6-2 6 2 6-2v14l-6 2-6-2-6 2z M9 4v14 M15 6v14" }]],
    skin: [["circle", { cx: "12", cy: "8", r: "3.5" }], ["path", { d: "M5 20c1-4.5 3.8-6.5 7-6.5s6 2 7 6.5" }]],
    mod: [["path", { d: "M4 7l8-4 8 4v10l-8 4-8-4z M4 7l8 4 8-4 M12 11v10" }]]
  };
  function glyph(kind) {
    var ns = "http://www.w3.org/2000/svg", svg = document.createElementNS(ns, "svg");
    svg.setAttribute("viewBox", "0 0 24 24");
    (glyphs[kind] || glyphs.map).forEach(function (g) {
      var e = document.createElementNS(ns, g[0]);
      Object.keys(g[1]).forEach(function (k) { e.setAttribute(k, g[1][k]); });
      svg.appendChild(e);
    });
    return svg;
  }
  var itemWords = {
    installed: ["ok", "Installed"], update: ["new", "Update"], download: ["new", "Download"], own: ["ok", "Your own"],
    off: ["", "Off"], refused: ["bad", "Not available"]
  };
  // a named skin's picture from the skins folder once it loaded, else the glyph stays
  var pics = {};
  function skinPicture(it, th) {
    var mod = it.kind === "mod" && it.card;
    if (!mod && (it.kind !== "skin" || !it.named || !state.art)) return;
    var url = "art/" + (mod ? "mods/" : "skins/") + encodeURIComponent(it.name) + ".png", key = it.kind + "|" + it.name + "|" + it.state;
    function put() { th.style.backgroundImage = 'url("' + url + '")'; th.classList.add("pic"); }
    if (pics[key] === true) { put(); return; }
    if (pics[key] === false) return;
    var im = new Image();
    im.onload = function () { pics[key] = true; put(); };
    im.onerror = function () { pics[key] = false; };
    im.src = url;
  }
  function itemTitle(it) { return it.named ? it.title : "A custom skin"; }
  var bars = {}; // a row's download bar by its identity: kind and name (never the title: two skins share "A custom skin")
  function itemRow(it) {
    var row = el("div", "it" + (it.on ? "" : " off"));
    var th = el("div", "th");
    th.appendChild(glyph(it.kind));
    skinPicture(it, th);
    row.appendChild(th);
    var mid = el("div");
    mid.appendChild(el("b", "", itemTitle(it)));
    (it.lines || []).forEach(function (l) { mid.appendChild(el("div", "d", l)); }); // a mod's description line
    var d = it.why || it.about;
    if (d) mid.appendChild(el("div", it.state === "refused" ? "d why" : "d", d)); // a refusal's sentence wraps, never cut
    row.appendChild(mid);
    var sz = el("div", "sz"), w = itemWords[it.state] || ["", it.state];
    sz.appendChild(el("i", w[0], w[1]));
    if (it.size) sz.appendChild(el("i", "", fmtSize(it.size)));
    row.appendChild(sz);
    var sw = el("div", "sw" + (it.on ? " on" : "") + (it.locked ? " lock" : ""));
    sw.setAttribute("role", "switch");
    sw.setAttribute("aria-checked", it.on ? "true" : "false");
    if (!it.locked) {
      sw.tabIndex = 0;
      var flip = function () {
        it.on = !it.on; // at once; a refusal draws the row again from the state
        sw.classList.toggle("on", it.on);
        sw.setAttribute("aria-checked", it.on ? "true" : "false");
        row.classList.toggle("off", !it.on);
        call("/api/switch", { tag: state.content.server, kind: it.kind, name: it.name, on: it.on }).then(function (r) {
          if (!r.ok) { drawnContent = ""; note(r.error, true); render(); }
        });
      };
      sw.addEventListener("click", flip);
      sw.addEventListener("keydown", function (e) { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); flip(); } });
    }
    row.appendChild(sw);
    var bar = el("div", "bar"), fillBar = el("i");
    bar.hidden = true;
    bar.appendChild(fillBar);
    row.appendChild(bar);
    bars[it.kind + "|" + it.name] = [bar, fillBar, sz.firstChild, w];
    return row;
  }
  var drawnContent = "";
  function renderContent(s, locked) {
    var c = state.content, box = $("items");
    $("content").classList.toggle("locked", locked);
    var key = JSON.stringify([c && [c.server, c.state, c.note, c.error, c.maps, c.skins, c.mods, c.mods_known, c.counted, c.skins_off, c.maps_off, c.room], !!state.art]);
    if (key !== drawnContent) {
      drawnContent = key;
      bars = {};
      var what = c && c.mods_known ? "maps, skins and mods" : "maps and skins"; // the heading: mods when rows show; the fetching line (no rows): the server's
      $("ctitle").textContent = what.charAt(0).toUpperCase() + what.slice(1);
      var mods = (c && c.mods) || [];
      var nodes = [], has = c && (c.maps.length || c.skins.length || mods.length);
      if (has) {
        if (c.maps.length) {
          var g = el("div", "grp", "Maps ");
          g.appendChild(el("small", "", c.maps.length + " offered" + (c.maps_off ? " · map downloads are off" : "")));
          nodes.push(g);
          c.maps.forEach(function (it) { nodes.push(itemRow(it)); });
        }
        if (c.skins.length) {
          var words = c.skins.length + (c.skins.length === 1 ? " skin" : " skins");
          if (c.skins_off) words += " · skin downloads are off";
          var gs = el("div", "grp", "Skins ");
          gs.appendChild(el("small", "", words));
          nodes.push(gs);
          c.skins.forEach(function (it) { nodes.push(itemRow(it)); });
        }
        if (mods.length) {
          var gm = el("div", "grp", "Mods ");
          gm.appendChild(el("small", "", mods.length + (mods.length === 1 ? " mod" : " mods") + " · built on your PC from your game"));
          nodes.push(gm);
          mods.forEach(function (it) { nodes.push(itemRow(it)); });
        }
      } else {
        var text = "", bad = false, busy = false;
        if (!c) text = s ? "" : "Add a server to play on.";
        else if (c.state === "failed") { text = c.error; bad = true; }
        else if (c.state === "fetching") { text = "Asking " + (s ? s.name : "the server") + " for its " + what; busy = true; }
        else if (s && otherVersion(s) && reachable(s)) text = versionText(s);
        else if (c.state === "none") text = c.note;
        else if (s && s.fixed) text = c.note || "Your own maps show here: put a map's folder into the maps folder beside Start-Client.";
        else text = c.note || "This server adds no maps or skins to your game.";
        var e = el("div", "empty" + (bad ? " bad" : ""));
        if (busy) { var mt = el("div", "meter run"); mt.appendChild(el("i")); e.appendChild(mt); }
        e.appendChild(el("div", "", text));
        nodes.push(e);
      }
      fill(box, nodes);
      var r = c && c.room;
      $("room").hidden = !(r && has);
      if (r) {
        var full = r.used > r.room;
        $("room").classList.toggle("over", full);
        $("roombar").style.width = (r.room > 0 ? Math.min(100, Math.round(r.used * 100 / r.room)) : 100) + "%";
        $("roomtext").textContent = full ? r.used + " maps on, room for " + r.room + ": switch " + (r.used - r.room) + " off" : r.used + " of " + r.room;
      }
    }
    // Play's downloads on their rows
    var dls = (c && state.state === "preparing") ? c.downloads : [], seen = {};
    dls.forEach(function (d) {
      var b = bars[d.kind + "|" + d.name];
      if (!b) return;
      seen[d.kind + "|" + d.name] = true;
      var running = d.state === "downloading" || d.state === "building";
      b[0].hidden = !running;
      b[1].style.width = (d.state === "building" ? 100 : d.size ? Math.min(100, Math.round(d.done * 100 / d.size)) : 0) + "%";
      b[2].className = d.state === "failed" ? "bad" : "new";
      b[2].textContent = d.state === "failed" ? "Failed" : d.state === "done" ? "Installed" : d.state === "building" ? "Building\u2026" : (d.size ? Math.round(d.done * 100 / d.size) + " %" : "Downloading");
      if (d.state === "done") b[2].className = "ok";
    });
    Object.keys(bars).forEach(function (k) {
      if (!seen[k] && !bars[k][0].hidden) { bars[k][0].hidden = true; bars[k][2].className = bars[k][3][0]; bars[k][2].textContent = bars[k][3][1]; }
    });
  }

  // ---- the dock ----
  var noteText = "", noteBad = false, noteFor = "";
  // note shows a call's answer in the dock until the state says something newer
  function note(text, bad) { noteText = text || ""; noteBad = !!bad; noteFor = stamp(); }
  function stamp() { return state ? [state.state, state.selected, state.error, state.exit, state.plays].join("|") : ""; }

  // playText says what Play does now: what it downloads first, when something is switched on and missing
  function playText() {
    var c = state.content, n = 0, size = 0;
    if (c) (c.maps || []).concat(c.skins || [], c.mods || []).forEach(function (it) {
      if (it.on && (it.state === "download" || it.state === "update")) { n++; size += it.size || 0; }
    });
    var start = "starts the game" + (state.login ? ", already logged in." : ".");
    if (!n) return "Ready. Play " + start;
    return "Play downloads " + n + (n === 1 ? " item" : " items") + (size ? " (" + fmtSize(size) + ")" : "") + ", then " + start;
  }

  function renderDock(s) {
    var st = state.state, acct = state.login ? state.account : null;
    var needLogin = state.login && !acct;
    // who
    var face = $("face");
    face.classList.toggle("in", !!acct);
    face.textContent = acct ? (acct.persona || acct.name || "?").charAt(0).toUpperCase() : "";
    if (!state.login) {
      $("wname").textContent = s ? s.name : "";
      $("wsub").textContent = "You log in on the game's own screen";
    } else if (acct) {
      $("wname").textContent = acct.persona || acct.name;
      $("wsub").textContent = acct.local ? "No password on this PC" : (acct.kept ? "Stays logged in" : "Logged in");
    } else {
      $("wname").textContent = "Not logged in";
      $("wsub").textContent = s ? s.name : "";
    }
    $("logout").hidden = !(acct && st === "main");
    $("logout").textContent = acct && acct.local ? "Change name" : "Log out";

    // what Play would do, and why not
    var blocked = "", review = false;
    if (!s) blocked = "Add a server first.";
    else if (otherVersion(s) && reachable(s)) blocked = versionText(s);
    else if (!s.fixed && s.key === "changed") blocked = s.name + " shows another key than the one you trusted. It can't be played on until its operator explains why.";
    else if (!s.fixed && s.key === "new") { review = !!s.served_key; blocked = "This server shows a key you haven't trusted yet. Review it first."; }
    else if (otherVersion(s)) blocked = versionText(s);

    // the bar and the line
    var p = state.progress, status = $("status");
    status.classList.toggle("idle", !p);
    if (p) {
      $("ptext").textContent = p.text;
      $("pdetail").textContent = p.detail || (p.pct >= 0 ? p.pct + " %" : "");
      $("pmeter").classList.toggle("run", p.pct < 0);
      $("pbar").style.width = p.pct < 0 ? "" : p.pct + "%";
      show("pmsg", "");
    } else {
      if (noteFor !== stamp()) noteText = "";
      var text = "", bad = false;
      if (st === "ingame") text = state.message || "Playing";
      else if (st === "quitting") text = "Closing";
      else if (noteText) { text = noteText; bad = noteBad; }
      else if (state.ban && state.ban.blocks) { text = state.ban.text; bad = true; }
      else if (state.error) { text = state.error; bad = true; }
      else if (blocked) text = blocked;
      else if (state.exit) text = state.exit;
      else if (needLogin) text = s && s.fixed ? "Pick a player name to play on this PC." : "Log in to play on " + s.name + ".";
      else text = playText();
      show("pmsg", text);
      $("pmsg").classList.toggle("bad", bad);
    }

    // the button
    var play = $("play"), side = $("side"), label = "Play", quiet = false, off = false, act = "play";
    if (st === "main") {
      if (review) { label = "Review key"; quiet = true; act = "review"; }
      else if (blocked || (acct && state.ban && state.ban.blocks)) off = true;
      else if (needLogin) { label = "Log in"; act = "login"; }
    } else if (st === "preparing") {
      var canCancel = state.content && state.content.cancel;
      label = canCancel ? "Cancel" : "Starting"; quiet = true; off = !canCancel; act = "cancel";
    } else if (st === "starting") { label = "Starting"; quiet = true; off = true; }
    else if (st === "ingame") { label = "Close game"; quiet = true; act = "closegame"; }
    else { label = "Closing"; quiet = true; off = true; }
    play.textContent = label;
    play.disabled = off || play.dataset.sent === stamp();
    play.classList.toggle("quiet", quiet);
    play.dataset.act = act;
    side.hidden = true;
  }

  $("play").addEventListener("click", function () {
    var act = this.dataset.act, s = selected(), btn = this;
    if (act === "login") { openLogin(); return; }
    if (act === "review") { openKey(); return; }
    var path = { play: "/api/play", cancel: "/api/play/cancel", closegame: "/api/game/close" }[act];
    if (!path || !s) return;
    btn.dataset.sent = stamp(); // once per state: the state's change frees it
    btn.disabled = true;
    call(path).then(function (r) {
      if (!r.ok) { btn.dataset.sent = ""; note(r.error, true); render(); }
    });
  });
  $("newver").addEventListener("click", function () {
    call("/api/update/install").then(function (r) { if (!r.ok) { note(r.error, true); render(); } });
  });
  $("logout").addEventListener("click", function () {
    var s = selected();
    if (state.account && state.account.local) { openLogin(); return; }
    if (s) call("/api/logout", { tag: s.tag }).then(function (r) { if (!r.ok) { note(r.error, true); render(); } });
  });

  // ---- log in ----
  function openLogin() {
    var s = selected();
    if (!s) return;
    var local = s.fixed || s.signup === "local";
    $("lh").textContent = local ? "Player name" : "Log in";
    $("llead").textContent = local ? "The server on this PC needs no account: pick the name you play with." : "Your account on " + s.name + ".";
    $("lnamel").textContent = local ? "Name" : "Email or name";
    $("lpwbox").hidden = local;
    $("lsignup").hidden = local || s.signup === "closed";
    $("lforgot").hidden = local;
    $("lmore").hidden = local;
    $("lgo").textContent = local ? "Use this name" : "Log in";
    $("lname").value = local && state.account ? state.account.name : recall("dg-name-" + s.tag);
    $("lpw").value = "";
    $("lgo").disabled = false;
    show("lerr", "");
    $("d-login").dataset.tag = s.tag;
    openDialog("d-login", !local && $("lname").value ? "lpw" : "lname");
  }
  $("lgo").addEventListener("click", function () {
    var tag = $("d-login").dataset.tag, name = $("lname").value.trim(), pw = $("lpw").value, btn = this;
    var local = $("lpwbox").hidden;
    if (!name) { show("lerr", local ? "Type a name." : "Type your login name."); return; }
    if (!local && !pw) { show("lerr", "Type your password."); return; }
    var label = btn.textContent;
    btn.disabled = true;
    btn.textContent = "Checking";
    show("lerr", "");
    call("/api/login", { tag: tag, name: name, password: local ? "" : pw, stay: !local && $("lstay").checked }).then(function (r) {
      btn.disabled = false;
      btn.textContent = label;
      $("lpw").value = "";
      if (!r.ok && r.ban) { showBan(r.ban); return; }
      if (!r.ok) { show("lerr", r.error || "Refused."); if (!local) $("lpw").focus(); return; }
      remember("dg-name-" + tag, name);
      closeDialog();
    });
  });
  function link(page) {
    call("/api/link", { tag: $("d-login").dataset.tag, page: page }).then(function (r) {
      show("lerr", r.ok ? "" : r.error);
      if (r.ok) $("llead").textContent = "The page opened in your browser. Come back here when you are done.";
    });
  }
  $("lsignup").addEventListener("click", function () { link("signup"); });
  $("lforgot").addEventListener("click", function () { link("password"); });

  // ---- servers: add, review, remove, refresh ----
  $("add").addEventListener("click", function () {
    $("aaddr").value = ""; $("aname").value = ""; show("aerr", "");
    $("ago").disabled = false;
    openDialog("d-add", "aaddr");
  });
  $("ago").addEventListener("click", function () {
    var addr = $("aaddr").value.trim(), name = $("aname").value.trim(), btn = this;
    if (!addr) { show("aerr", "Type the server's address."); return; }
    btn.disabled = true;
    btn.textContent = "Looking";
    show("aerr", "");
    call("/api/add", { address: addr, name: name }).then(function (r) {
      btn.disabled = false;
      btn.textContent = "Add";
      if (!r.ok) { show("aerr", r.error || "Refused."); return; }
      closeDialog();
    });
  });
  function openKey() {
    var s = selected();
    if (!s || !s.served_key) return;
    $("kname").textContent = s.name + " (" + address(s) + ")";
    $("kfp").textContent = s.fingerprint;
    show("kerr", "");
    $("kgo").disabled = false;
    $("d-key").dataset.tag = s.tag;
    $("d-key").dataset.key = s.served_key;
    openDialog("d-key");
  }
  $("kgo").addEventListener("click", function () {
    var d = $("d-key"), btn = this;
    btn.disabled = true;
    call("/api/trust", { tag: d.dataset.tag, key: d.dataset.key }).then(function (r) {
      btn.disabled = false;
      if (!r.ok) { show("kerr", r.error || "Refused."); return; }
      closeDialog();
    });
  });
  $("sremove").addEventListener("click", function () {
    var s = selected();
    if (!s || s.fixed) return;
    ask("Remove this server", "Remove " + s.name + " from your servers? Its trusted key stays on this PC.", "Remove", function () {
      call("/api/remove", { tag: s.tag }).then(function (r) { if (!r.ok) { note(r.error, true); render(); } });
    });
  });
  $("srefresh").addEventListener("click", function () {
    var s = selected();
    if (s) call("/api/content/refresh", { tag: s.tag }).then(function (r) { if (!r.ok) { note(r.error, true); render(); } });
  });

  function renderMain() {
    app.dataset.view = "main";
    app.classList.toggle("art", !!(state.art && state.art.backdrop));
    $("ver").textContent = "Version " + state.version;
    var s = selected(), locked = state.state !== "main";
    renderServers(locked);
    renderTools();
    renderHero(s);
    renderContent(s, locked);
    renderDock(s);
    renderSettings();
    $("newver").hidden = !state.update_ready;
    $("newver").textContent = "Update to " + (state.update_ready || "");
    $("newver").disabled = locked;
    // a game starts: what can't be done meanwhile closes; the settings, Start-Client's own question, a ban and a warning stay
    if (locked && ["", "d-set", "d-warn", "d-ban"].indexOf(openId) < 0 && !(openId === "d-ask" && askNo)) closeDialog();
    notices();
    renderQuestion();
    renderShow();
  }

  // ---- before the game exists: the install, an update, the wait ----
  var filled = false, leaving = false, leadText = $("ilead").textContent, shownStep = -2;
  var stepNames = { download: "Downloading", check: "Checking the files", setup: "Setting up" };
  function renderSetup() {
    var s = state.state, f = state.first;
    app.dataset.view = "setup";
    app.classList.remove("art");
    var install = s === "first" || s === "setup", upd = s === "update" || s === "updating";
    $("install").hidden = !install;
    $("update").hidden = !upd;
    $("wait").hidden = install || upd;
    if (install) {
      if (!filled) { $("fsrc").value = f.source || ""; $("fdst").value = f.folder || ""; filled = true; }
      $("ihead").textContent = f.repair ? "Repair Dawngate" : s === "setup" ? "Installing Dawngate" : "Install Dawngate";
      $("ilead").textContent = f.repair || (s === "setup" ? (f.zip ? "From " + f.zip : "From " + (f.source || "the download")) + ", into " + f.folder + "." : leadText);
      $("iform").hidden = s !== "first";
      $("iwork").hidden = s !== "setup";
      var notes = ["1.3 GB to download, 3 GB on the disk. A file that doesn't match the original is refused."];
      if (f.then && f.then.length) notes.push("If that address fails: " + f.then.join(", ") + ".");
      if (f.replace) notes.push("A download replaces " + f.replace + " once it has passed its check.");
      $("fnotes").textContent = notes.join(" ");
      ["fsrc", "fdst", "fbrowse", "fzip", "fgo"].forEach(function (id) { $(id).disabled = s !== "first" || f.dialog; });
      show("ferr", s === "first" ? state.error : "");
      if (s === "setup") {
        // the bar is the running step's own measure; the three marks say how far the whole install is
        var spans = $("fsteps").children, cur = -1, pct = 0;
        for (var i = 0; i < 3; i++) {
          var v = f.steps[i];
          spans[i].className = v === -2 ? "skip" : v >= 100 ? "done" : v >= 0 ? "on" : "";
          if (v >= 0 && v < 100 && cur < 0) { cur = i; pct = v; }
        }
        if (cur < 0) pct = f.steps[2] >= 100 ? 100 : 0;
        if (cur !== shownStep) { // a new step starts its bar at the left without sliding back
          shownStep = cur;
          $("fbar").style.transition = "none";
          $("fbar").style.width = "0%";
          void $("fbar").offsetWidth;
          $("fbar").style.transition = "";
        }
        $("fbar").style.width = pct + "%";
        $("fpct").textContent = pct + " %";
        $("fwhat").textContent = stepNames[f.step] || "Working";
        $("fline").textContent = f.detail || "";
      }
    }
    var lines = state.lines || [], last = lines.length ? lines[lines.length - 1] : "";
    if (upd) {
      $("utext").textContent = f.update ? "Version " + f.update.tag + " is available. You have " + f.update.own + "." : "";
      $("uline").textContent = s === "updating" ? last : "";
      $("uyes").disabled = $("uno").disabled = s !== "update";
      show("uerr", s === "update" ? state.error : "");
    }
    if (!install && !upd) {
      var failed = s === "failed";
      $("wait").classList.toggle("failed", failed);
      $("wtext").textContent = failed ? (state.error || "Start-Client stopped.") : (state.message || "Getting the launcher ready");
      $("wline").textContent = failed ? "" : last;
      // the copy's setup counts its steps: the bar shows how far it is; before that it just runs
      var ready = s === "loading" && f && f.ready >= 0 ? f.ready : -1, bar = $("wbar");
      bar.classList.toggle("run", ready < 0);
      bar.firstElementChild.style.width = ready < 0 ? "" : ready + "%";
      $("wclosebtn").hidden = !failed;
      if (s === "restarting" && !leaving) {
        leaving = true;
        over = true;
        setTimeout(function () { post("close"); try { window.close(); } catch (e) { /* a browser tab stays open */ } }, 300);
      }
    }
  }
  $("fgo").addEventListener("click", function () {
    var source = $("fsrc").value.trim(), folder = $("fdst").value.trim();
    if (!source) { show("ferr", "Type the address to download Dawngate.zip from."); return; }
    if (!folder) { show("ferr", "Choose a folder to install to."); return; }
    this.disabled = true;
    call("/api/first", { source: source, folder: folder }).then(function (r) { if (!r.ok) show("ferr", r.error); });
  });
  $("fzip").addEventListener("click", function () {
    call("/api/pick-zip", { folder: $("fdst").value.trim() }).then(function (r) { if (!r.ok && r.error) show("ferr", r.error); });
  });
  $("fbrowse").addEventListener("click", function () {
    call("/api/pick-folder", { folder: $("fdst").value.trim() }).then(function (r) {
      if (r.ok && r.folder) $("fdst").value = r.folder;
      else if (!r.ok && r.error) show("ferr", r.error);
    });
  });
  $("uyes").addEventListener("click", function () { call("/api/update", { now: true }).then(function (r) { if (!r.ok) show("uerr", r.error); }); });
  $("uno").addEventListener("click", function () { call("/api/update", { now: false }).then(function (r) { if (!r.ok) show("uerr", r.error); }); });
  $("wclosebtn").addEventListener("click", function () { post("close"); call("/api/quit"); });

  // the project's emblem beside each wordmark, when Start-Client has one (GET /emblem)
  (function () {
    var im = new Image();
    im.onload = function () {
      Array.prototype.forEach.call(document.querySelectorAll(".mark"), function (e) { e.src = "emblem"; e.hidden = false; });
    };
    im.src = "emblem";
  })();

  // ---- the login music (LOGINMUSIC): the game's own, from the player's copy (art/login_music.ogg). It plays while
  // the launcher shows (main, and while Play prepares), fades out when the game starts and comes back from its start
  // when the game has ended; the speaker in the strip turns it off and on, and Start-Client keeps that choice ----
  var tune = null, tuneVol = 0, tuneTarget = 0, tuneTimer = 0, tuneFresh = false, tuneLocked = false, musicSent = null;
  // the volume (the meter's peaks at 0.4 were 0.63, about twice the game's own music in a match, 0.15 to 0.34), and the
  // seconds of the fade in and out
  var TUNE_LEVEL = 0.3, TUNE_IN = 2.5, TUNE_OUT = 1.5;
  function musicOn() { return musicSent !== null ? musicSent : !!(state && state.music_on); }
  function renderMusic() {
    var there = !!(state && !state.first && state.art && state.art.music), on = musicOn(), b = $("wmusic");
    if (state && musicSent !== null && !!state.music_on === musicSent) musicSent = null; // Start-Client has it
    b.hidden = !there;
    b.classList.toggle("muted", !on);
    b.title = on ? "Turn the music off" : "Turn the music on";
    b.setAttribute("aria-pressed", on ? "true" : "false");
    var st = state ? state.state : "";
    if (st === "starting" || st === "ingame" || st === "quitting") tuneFresh = true; // after the game: from its start
    tuneTo(there && on && !over && (st === "main" || st === "preparing"));
  }
  function tuneTo(play) {
    if (play && !tune) {
      tune = new Audio("art/login_music.ogg");
      tune.loop = true;
      tune.volume = 0;
    }
    if (!tune) return;
    tuneTarget = play ? TUNE_LEVEL : 0;
    if (play && tune.paused) {
      if (tuneFresh) { try { tune.currentTime = 0; } catch (e) { /* not loaded yet: it starts there anyway */ } }
      tuneFresh = false;
      var p = tune.play();
      // a browser without the window's autoplay switch: the first click starts it
      if (p && p.catch) p.catch(function () { tuneLocked = true; });
    }
    if (!tuneTimer && tuneVol !== tuneTarget) tuneTimer = setInterval(tuneStep, 50);
  }
  function tuneStep() {
    var up = tuneTarget > tuneVol, step = TUNE_LEVEL * 0.05 / (up ? TUNE_IN : TUNE_OUT);
    tuneVol = up ? Math.min(tuneTarget, tuneVol + step) : Math.max(tuneTarget, tuneVol - step);
    tune.volume = tuneVol;
    if (tuneVol === tuneTarget) {
      clearInterval(tuneTimer);
      tuneTimer = 0;
      if (tuneVol === 0) tune.pause();
    }
  }
  document.addEventListener("pointerdown", function (e) {
    if (!tuneLocked || e.target.closest("#wmusic")) return;
    tuneLocked = false;
    if (tune && tuneTarget > 0) tune.play().catch(function () { tuneLocked = true; });
  }, true);
  $("wmusic").addEventListener("click", function () {
    var on = !musicOn();
    musicSent = on; // at once; Start-Client's state follows
    tuneLocked = false;
    renderMusic();
    call("/api/music", { on: on }).then(function (r) {
      if (!r.ok) { musicSent = null; note(r.error, true); render(); }
    });
  });

  function render() {
    if (!state || over) return;
    renderMusic();
    if (state.first) renderSetup();
    else renderMain();
    if (!shown) {
      // the window stays hidden behind the loading logo until this message: sent once the page's type is loaded and
      // two frames have been drawn (or, should a font never arrive, after a second)
      shown = true;
      var said = false, say = function () {
        if (said) return;
        said = true;
        requestAnimationFrame(function () { requestAnimationFrame(function () { post("shown"); }); });
      };
      if (document.fonts && document.fonts.ready) document.fonts.ready.then(say, say);
      setTimeout(say, 1000);
    }
  }

  // ended: Start-Client is gone (its window closes with it; a browser tab says so)
  function ended(text) {
    over = true;
    renderMusic(); // fades out: Start-Client is gone
    app.dataset.view = "setup";
    $("install").hidden = true; $("update").hidden = true; $("wait").hidden = false;
    $("wait").classList.add("failed");
    $("wtext").textContent = text || "Start-Client has ended. Start it again to open the launcher.";
    $("wline").textContent = "";
    $("wclosebtn").hidden = !wv;
    closeDialog();
  }

  function poll() {
    if (over) return;
    api("GET", "/api/state" + (mark ? "?after=" + mark : "")).then(function (r) {
      if (!r.ok) throw new Error("refused");
      var next = r.headers.get("X-Dawngate-State") || "";
      return r.json().then(function (s) {
        failures = 0;
        if (s && s.state) { mark = next; state = s; render(); }
        poll();
      });
    }).catch(function () {
      failures++;
      if (failures >= 4 || (state && state.state === "quitting")) { ended(); return; }
      setTimeout(poll, 400);
    });
  }

  if (!token) {
    ended("This window belongs to Start-Client: start Start-Client.exe, which opens it.");
    post("shown");
    return;
  }
  poll();
})();
