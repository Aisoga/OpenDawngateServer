package mods

import (
	"net/netip"
	"strings"

	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/tunnel"
)

// ModVersions is where the server learns which builds of the mods exist (MOD4's R2): the host copy's installed mods
// with their versions, and per client what its session hello said it holds. Their wiring points are in one file,
// server/internal/dgserver/modsources.go (MOD2's modc.ReadInstalled of --gms-dir's host copy; MOD6's session hello
// through tunnel.Addr, FromHello). The tests use fakes.
type ModVersions interface {
	// HostMods are the host copy's installed mods by id (nil: none known). Read once, at the start.
	HostMods() map[string]Installed
	// ClientMods is what c's client said it holds (Named false: it said nothing about mods).
	ClientMods(c ClientRef) ClientMods
}

// Installed is one mod built into a copy: the build's version (the SHA-256 of MOD2's build, hex) and its variant
// Level per base Level (the host copy's manifest: "SM_Map_v5" -> "SM_Map_v5_mod_<id>").
type Installed struct {
	Version string
	Levels  map[string]string
	// Bases are every base Level of its manifest's level lines (lower case), with or without a variant: the levels the
	// build made it playable on, a bundled map's among them (MODMAPS: a bundled map counts only when the build made it)
	Bases map[string]bool
}

// ClientRef names a client for ClientMods: its tunnel session (nil without the tunnel) and its address.
type ClientRef struct {
	Tunnel *tunnel.Addr
	Addr   netip.Addr
}

// ClientMods is what a client's hello said about mods. Named false: it said nothing (a Start-Client from before the
// list, a client without the tunnel: a developer lane); the guard then treats it as holding no mod unless it is a
// direct client --trust-maps names (blaze/modguard.go). Mods are its copy's mods by id with their versions; RankGate: its exe has
// the rankgate patch.
type ClientMods struct {
	Named    bool
	Mods     map[string]string
	RankGate bool
}

// FromHello is ClientMods for a client's tunnel session t (MOD6): what its Start-Client's session hello named, its
// copy's manifest when the game started (tunnel.Addr.Mods: version 7) with rankgate's flag. A hello before version 7,
// or a client without the tunnel (nil), names nothing: Named false (MOD4FIX: such a client holds no mod).
func FromHello(t *tunnel.Addr) ClientMods {
	if t == nil {
		return ClientMods{}
	}
	ms, rankGate, named := t.Mods()
	if !named {
		return ClientMods{}
	}
	return ClientMods{Named: true, Mods: ms, RankGate: rankGate}
}

// NoVersions is the ModVersions of a server without either source: the host copy holds no known build and every
// client names nothing.
type NoVersions struct{}

// HostMods knows none.
func (NoVersions) HostMods() map[string]Installed { return nil }

// ClientMods names nothing.
func (NoVersions) ClientMods(ClientRef) ClientMods { return ClientMods{} }

// The reasons a client can't play a mod (Verdict.Reason), and a game is created without one (Fallback's).
const (
	ReasonNotOffered = "not offered" // the server doesn't offer the mod (to custom games)
	ReasonMap        = "map"         // the mod isn't playable on the game's map
	ReasonMissing    = "missing"     // the client's copy lacks the mod
	ReasonVersion    = "version"     // the client's copy holds another version of it
	ReasonRankGate   = "rankgate"    // the client's exe lacks the rankgate patch the mod needs
	ReasonUnchecked  = "unchecked"   // the client named no mods, and --trust-maps doesn't name it
	ReasonUnbuilt    = "unbuilt"     // the host copy has no build of the mod (no version), so no game plays it
	ReasonHost       = "host"        // the game's match host can't play it (no feature mods, or no rankgate)
)

// Verdict is CheckClient's answer: OK, or the reason and the log's words.
type Verdict struct {
	OK     bool
	Reason string
	Why    string
}

// CheckClient is the version check of a client that named its mods (cm.Named) against pm: it holds pm at the host
// copy's version, and has rankgate when pm needs it by its hello's word. A mod without a host copy version is held by
// nobody (ReasonUnbuilt). Decided false when cm named nothing: the caller then lets in only a direct client
// --trust-maps names (blaze/modguard.go; MOD4FIX: a release proves no mod).
func CheckClient(pm *PlayableMod, cm ClientMods) (v Verdict, decided bool) {
	if pm.Version == "" {
		return Verdict{Reason: ReasonUnbuilt, Why: "the host copy has no build of " + pm.ID}, true
	}
	if !cm.Named {
		return Verdict{}, false
	}
	have, ok := cm.Mods[pm.ID]
	switch {
	case !ok:
		return Verdict{Reason: ReasonMissing, Why: "its copy has no " + pm.ID}, true
	case have != pm.Version:
		return Verdict{Reason: ReasonVersion, Why: "its copy's " + pm.ID + " is " + short(have) + ", not the server's " +
			short(pm.Version)}, true
	case pm.NeedsRankGate && !cm.RankGate:
		return Verdict{Reason: ReasonRankGate, Why: "its game lacks the rankgate patch " + pm.ID + " needs"}, true
	}
	return Verdict{OK: true, Why: "its copy's " + pm.ID + " is the server's version " + short(pm.Version)}, true
}

// HostModsOf is ModVersions.HostMods' map for a copy's manifest (modc.ReadInstalled: game\DG_Mods.txt in the folder
// holding game\): each mod's version, its build's (modc's SHA-256), and its base Level -> variant Level names (a
// level line without a variant is left out). ok false: the copy has no manifest, so no mod.
func HostModsOf(copy string) (out map[string]Installed, ok bool, err error) {
	ins, ok, err := modc.ReadInstalled(copy)
	if err != nil || !ok {
		return nil, ok, err
	}
	out = map[string]Installed{}
	for _, m := range ins {
		in := Installed{Version: m.Version, Levels: map[string]string{}, Bases: map[string]bool{}}
		for _, l := range m.Levels {
			in.Bases[strings.ToLower(l.Base)] = true
			if l.Variant != "" {
				in.Levels[l.Base] = l.Variant
			}
		}
		out[m.ID] = in
	}
	return out, true, nil
}
