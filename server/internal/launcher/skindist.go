package launcher

import (
	"fmt"
	"io"
	"strings"
	"sync"

	"dawngate/server/internal/skindist"
)

// Start-Client.ini's skin delivery key (SKINDIST1): skin_download (on, the default, or off; --skin-download).
const SkinDownloadKey = "skin_download"

// ServeSkinsKey is Start-Server.ini's skin delivery switch (dgserver --serve-skins: on, the default, or off).
const ServeSkinsKey = "serve_skins"

func init() {
	clientKeys = append(clientKeys, SkinDownloadKey)
	serverKeys = append(serverKeys, ServeSkinsKey)
}

// ServeSkinsFlags are dgserver's --serve-skins for Start-Server.ini's serve_skins when it is set.
func ServeSkinsFlags(cfg Config) []string { return keyFlags(cfg, []string{ServeSkinsKey}) }

// skinDownloadOn reads the skin downloads switch: the flag (--skin-download) or Start-Client.ini's skin_download, on
// (the default) or off. Off is the player's whole choice about custom skins (SKINFALL5): no delivery and no start's
// fetch of skins, the copy's setup builds only the player's own packages (PlayerSkinSetup), and the session hello
// says so (tunnel.Client.SkinDownloadsOff), so the server's login notice says nothing about skins.
func skinDownloadOn(flagValue string, ccfg Config) (bool, error) {
	switch v := strings.ToLower(strings.TrimSpace(firstNonEmpty(flagValue, ccfg[SkinDownloadKey]))); v {
	case "", "on", "auto":
		return true, nil
	case "off":
		return false, nil
	default:
		return false, fmt.Errorf("skin_download %q: on or off", v)
	}
}

// skinDownloadSetting is skin delivery for Start-Client's picker front: on unless the flag or Start-Client.ini says
// off, into the skins folder beside the programs; its lines go to out. why is the start-up line. What an earlier run
// left in the folder's .incoming (closed during a download) is removed first.
func skinDownloadSetting(flagValue string, ccfg Config, exeDir string, out io.Writer) (sd *SkinDownload, why string, err error) {
	on, err := skinDownloadOn(flagValue, ccfg)
	if err != nil {
		return nil, "", err
	}
	if !on {
		return nil, "skin delivery off (skin_download = off): the game holds only your own skin packages from " +
			SkinsDir(exeDir) + " (a server's delivered ones stay there, unused)", nil
	}
	if err := skindist.Leftovers(SkinsDir(exeDir)); err != nil {
		fmt.Fprintf(out, "  skins    note: %v\n", err)
	}
	var mu sync.Mutex
	sd = &SkinDownload{Dir: SkinsDir(exeDir), Limits: skindist.DefaultLimits(), Notify: func(line string) {
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprintf(out, "  skins    %s\n", line)
	}}
	return sd, fmt.Sprintf("a server's custom skins this copy lacks are downloaded at the login into %s (at most %s a "+
		"skin; skin_download = off turns it off)", sd.Dir, skindist.Bytes(sd.Limits.Total)), nil
}
