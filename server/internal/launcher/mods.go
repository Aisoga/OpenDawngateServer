package launcher

import (
	"os"
	"path/filepath"
)

// Mods on a server Start-Server runs (MOD4: mods in dgserver): the mods folder beside the
// programs (exeDir\mods) is dgserver's --mods, and Start-Server.ini's custom_mods its --custom-mods. Building the mods
// into the copies is the setup's (MOD2), handing them to the players' Start-Clients the delivery's (MOD6).

// ModsFolderName is the mods folder's name beside the programs.
const ModsFolderName = "mods"

// CustomModsKey is Start-Server.ini's key of the mods a custom game's creator may pick.
const CustomModsKey = "custom_mods"

// ModsFlags are dgserver's --mods for the mods folder beside the programs, when there is one.
func ModsFlags(exeDir string) []string {
	dir := filepath.Join(exeDir, ModsFolderName)
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return nil
	}
	return []string{"--mods=" + dir}
}

// ServerModsDir is a server's Setup.Mods (MOD6, R3): the mods folder beside the programs when there is one ("": none,
// and the setup takes the copies' mods out). Start-Server, This PC and a host machine's Start-Server build every mod
// of it into their copies; a host machine's folder is the operator's copy of the main server's (as its maps and skins).
func ServerModsDir(exeDir string) string {
	dir := filepath.Join(exeDir, ModsFolderName)
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return ""
	}
	return dir
}

// ModFlags are dgserver's --custom-mods for the custom_mods key when it is set (an empty or missing key, as in a file
// from an earlier release, keeps dgserver's default: none). It comes before server_flags; dgserver checks it.
func ModFlags(cfg Config) []string { return keyFlags(cfg, []string{CustomModsKey}) }
