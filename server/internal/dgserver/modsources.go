package dgserver

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/mods"
)

// The wiring points of the mods' versions (MOD4's R2: mods.ModVersions), in this one file:
//
//   - HostMods (wired since MOD2 exists): the host copy's installed mods, read with modc.ReadInstalled from --gms-dir's
//     copy (its game\DG_Mods.txt, which the setup writes) once at the start, as the maps' versions are (maps.go
//     mapVersions): each mod's version (its build's SHA-256, which createGame.mod carries) and its base Level ->
//     variant Level names. A mod the manifest doesn't hold has no version (mods.Offer's start-up line) and no game
//     plays it (MOD4FIX: a create that picks it gets a game without it, custom.mods doesn't list it, --test-mod with it
//     stops the start).
//   - agentMods (MOD6): the same read of a host machine's own host copy, named to the main server in agentAuth at each
//     registration (gmshost.AgentLink.Mods); the main server keeps them per machine (gmshost SetMachineMods) and places
//     a game with a mod only on a machine that holds it at the game's version.
//   - ClientMods (MOD6): the session hello (mods.FromHello: tunnel.Addr.Mods, version 7: the mods its Start-Client's
//     copy holds with their versions, and whether its exe has the rankgate patch). A Start-Client of an earlier release
//     names no list: Named false, so it holds no mod (the guard fails closed, MOD4FIX; blaze/modguard.go holdsMod).
//     Only a direct client whose address --trust-maps names (a developer lane) is let in without a list.

// modSources is this server's mods.ModVersions.
type modSources struct {
	host map[string]mods.Installed // the host copy's manifest (newModSources)
}

// newModSources reads the host copy gmsDir's installed mods (modc.ReadInstalled); notes are the start-up lines.
func newModSources(gmsDir string) (modSources, []string) {
	if gmsDir == "" {
		return modSources{}, nil
	}
	exe, err := gmshost.ResolveExe(gmsDir)
	if err != nil {
		return modSources{}, []string{fmt.Sprintf("mods: the host copy's builds not read: %v", err)}
	}
	copy := filepath.Dir(filepath.Dir(exe)) // the folder holding game\
	host, ok, err := mods.HostModsOf(copy)
	switch {
	case err != nil:
		return modSources{}, []string{fmt.Sprintf("WARNING: mods: the host copy's manifest doesn't read (%v): no mod has a "+
			"host copy version", err)}
	case !ok:
		return modSources{}, nil // no manifest: no mod built there (Offer's lines name each mod)
	}
	return modSources{host: host}, []string{fmt.Sprintf("mods: the host copy %s holds %d built mod(s)", copy, len(host))}
}

// HostMods are the host copy's installed mods (read at the start).
func (s modSources) HostMods() map[string]mods.Installed { return s.host }

// ClientMods is what a client's session hello said about mods (mods.FromHello; a client without the tunnel: nothing).
func (modSources) ClientMods(c mods.ClientRef) mods.ClientMods { return mods.FromHello(c.Tunnel) }

// agentMods is gmshost.AgentLink.Mods for a host machine (R6): its host copy's manifest (--gms-dir's game\DG_Mods.txt,
// mods.HostModsOf), read again at each registration, so a restart after the operator copied another mods folder and
// set the copy up reports that set; each mod with its build's version, in id order, at most gmshost.MaxOfferedMods. No
// manifest (no mods built there) or one that doesn't read: none, with a line; the main server then places no game
// with a mod on this machine.
func (c config) agentMods(ag *gmshost.Agent) func() []gmshost.OfferedMod {
	gmsDir := c.gmsDir
	return func() []gmshost.OfferedMod {
		ms, why := hostCopyMods(gmsDir)
		if why != "" {
			ag.Log.Logf("agent", "this host copy's mods: %s: none named to the main server", why)
			return nil
		}
		var parts []string
		for _, m := range ms {
			parts = append(parts, m.ID+" "+m.Version[:16])
		}
		if len(parts) == 0 {
			parts = []string{"none"}
		}
		ag.Log.Logf("agent", "this host copy's mods named to the main server: %s", strings.Join(parts, ", "))
		return ms
	}
}

// hostCopyMods are the mods of the host copy gmsDir's manifest as an agent names them (why: the reason for none).
func hostCopyMods(gmsDir string) ([]gmshost.OfferedMod, string) {
	if gmsDir == "" {
		return nil, "no host copy (--gms-dir)"
	}
	exe, err := gmshost.ResolveExe(gmsDir)
	if err != nil {
		return nil, fmt.Sprintf("the host copy: %v", err)
	}
	host, ok, err := mods.HostModsOf(filepath.Dir(filepath.Dir(exe)))
	switch {
	case err != nil:
		return nil, fmt.Sprintf("its manifest doesn't read (%v)", err)
	case !ok:
		return nil, "no mods built there (no game\\DG_Mods.txt)"
	}
	ids := make([]string, 0, len(host))
	for id := range host {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var out []gmshost.OfferedMod
	for _, id := range ids {
		if len(out) == gmshost.MaxOfferedMods {
			break
		}
		out = append(out, gmshost.OfferedMod{ID: id, Version: host[id].Version})
	}
	return out, ""
}
