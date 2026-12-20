// Package roletip makes DG_RoleVim.package, the scripts of the role-vim tooltip: hovering the match HUD's role icon
// shows the vim the player's role has earned, split by bonus. The package is our own code only (the Lua sources in
// scripts/), the same bytes for every copy, so it needs no game file to build.
//
// The bridge: the match host keeps four carrier modifiers on each human player and sets their stack counts; the
// HUD's class asks the game's Global.GetAbilityDescription("modifier_DG_RoleVim"), whose TranslateToken reads those
// stacks on the local player's creature, so the answer is the HUD table's line "dgrolevim <r> <a> <b> <c>":
//
//	r  modifier_DG_RoleVim_Role  the role: 1 Gladiator, 2 Tactician, 3 Hunter, 4 Predator (0: no carrier)
//	a  modifier_DG_RoleVim_1     Gladiator: killing blows on lane minions; Tactician: near minions and creatures
//	                             when they die; Hunter: bonus vim from jungle creatures; Predator: kills
//	b  modifier_DG_RoleVim_2     Gladiator: stored vim; Tactician: ranged hits on enemy shapers; Predator: assists
//	c  modifier_DG_RoleVim_3     Tactician: melee hits on enemy shapers; Predator: spirit well workers
//
// a, b and c are whole vim; a part a role doesn't have stays 0, and so does every token whose carrier is missing.
// The carriers have no icon and no name (never on the buff bar), last the whole match (deactivationType 0, not
// ended by a death) and hold up to maxStackCount 8000000 (the game's SetStackCount clamps to it).
//
// The package also holds the scripts of the scoreboard's power levels (client_ui/powerboard), which work the same way:
// the text script modifier_DG_Power and its six carriers modifier_DG_Power_Roster and _1 to _5, whose stack counts are
// all ten players' teams and levels (gms/core/mods/powerboard.h), in a match whose mod has a power level.
//
// Both copies need the package: the client to answer GetAbilityDescription (an unknown name asserts there), the
// match host to create the carriers. For game\Data\*.package the scripts' loader lists every package's keys, so a
// new script in an added package registers like a shipped one; the names are new, so nothing of the game's is
// replaced.
package roletip

import (
	"bytes"
	"embed"
	"fmt"
	"strings"

	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/pytext"
)

// The package, in a copy.
const (
	PackageFile    = "DG_RoleVim.package"
	PackageRel     = "game/Data/" + PackageFile
	ScriptType     = 0x3681D755 // FNV-1 of "lua": every ServerData script
	ModifiersGroup = 0xFC0FF8F5 // FNV-1 of "modifiers": the folder of the modifier scripts
)

// PackageSHA256 is BuildPackage's SHA-256 (the tests check it): a setup can take a file with this digest as current.
const PackageSHA256 = "40da623460f83da692f2dcef9485dc682f273cd504826ba06e9471af7b96d3c3"

// The scripts' names: the text the HUD class asks for and the four carriers the host sets.
const (
	Display = "modifier_DG_RoleVim"
	Role    = "modifier_DG_RoleVim_Role"
	Slot1   = "modifier_DG_RoleVim_1"
	Slot2   = "modifier_DG_RoleVim_2"
	Slot3   = "modifier_DG_RoleVim_3"
)

// The scoreboard's power levels: the text the class asks for and the carriers, the roster first, then the pairs of
// player indices 0 and 1 to 8 and 9.
const PowerDisplay = "modifier_DG_Power"

var PowerCarriers = []string{"modifier_DG_Power_Roster", "modifier_DG_Power_1", "modifier_DG_Power_2",
	"modifier_DG_Power_3", "modifier_DG_Power_4", "modifier_DG_Power_5"}

// Scripts are the package's scripts in its order: the display script, then the carriers r, a, b, c; then the same for
// the power levels.
var Scripts = append([]string{Display, Role, Slot1, Slot2, Slot3, PowerDisplay}, PowerCarriers...)

// Carriers are the four carriers in token order (r, a, b, c).
var Carriers = []string{Role, Slot1, Slot2, Slot3}

// MaxStackCount is the carriers' maxStackCount: below 2^24, so the client's 4-byte float Lua numbers hold it exactly.
const MaxStackCount = 8000000

// PowerMaxStackCount is the power level carriers' (gms/core/mods/powerboard.h's kMaxStacks).
const PowerMaxStackCount = 2000000

//go:embed scripts/*.lua
var sources embed.FS

// Source is a script's Lua source as the package holds it: ASCII with LF line ends (a Windows checkout may give the
// file CRLF; the package is the same on every system).
func Source(name string) ([]byte, error) {
	b, err := sources.ReadFile("scripts/" + name + ".lua")
	if err != nil {
		return nil, err
	}
	b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	for i, c := range b {
		if c >= 0x80 || (c < 0x20 && c != '\n') {
			return nil, fmt.Errorf("roletip: %s: byte 0x%02X at %d is not printable ASCII", name, c, i)
		}
	}
	return b, nil
}

// Instance is a script's key instance: FNV-1 of its lower-cased name, as the shipped scripts' keys.
func Instance(name string) uint32 { return pytext.FNV1([]byte(strings.ToLower(name))) }

// Entries are the package's entries: each script's source under type ScriptType, group ModifiersGroup and its
// Instance, stored uncompressed (the client's loader takes source text as well as compiled chunks).
func Entries() ([]dbpf.NewEntry, error) {
	out := make([]dbpf.NewEntry, 0, len(Scripts))
	for _, name := range Scripts {
		src, err := Source(name)
		if err != nil {
			return nil, err
		}
		out = append(out, dbpf.NewEntry{Type: ScriptType, Group: ModifiersGroup, Instance: uint64(Instance(name)),
			Data: src})
	}
	return out, nil
}

// BuildPackage is DG_RoleVim.package's bytes, checked by reading them back.
func BuildPackage() ([]byte, error) {
	entries, err := Entries()
	if err != nil {
		return nil, err
	}
	out := dbpf.WritePackage(entries)
	if err := dbpf.CheckRoundTrip(out, entries); err != nil {
		return nil, fmt.Errorf("roletip: %w", err)
	}
	return out, nil
}
