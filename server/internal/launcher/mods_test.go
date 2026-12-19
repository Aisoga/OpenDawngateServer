package launcher

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"dawngate/server/internal/setup"
)

// MOD4 (R1): Start-Server.ini's custom_mods is dgserver's --custom-mods (an empty key none), and the mods folder beside
// the programs its --mods (none without the folder).
func TestModFlags(t *testing.T) {
	if got := ModFlags(Config{CustomModsKey: " tm_ranks,tm_rules "}); !reflect.DeepEqual(got, []string{"--custom-mods=tm_ranks,tm_rules"}) {
		t.Errorf("custom_mods: %v", got)
	}
	if got := ModFlags(Config{CustomModsKey: ""}); got != nil {
		t.Errorf("empty: %v", got)
	}
	dir := t.TempDir()
	if got := ModsFlags(dir); got != nil {
		t.Errorf("no folder: %v", got)
	}
	if err := os.Mkdir(filepath.Join(dir, ModsFolderName), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := ModsFlags(dir); !reflect.DeepEqual(got, []string{"--mods=" + filepath.Join(dir, "mods")}) {
		t.Errorf("the folder: %v", got)
	}
}

// MOD4: This PC's server follows the folder's Start-Server.ini's custom_mods (as custom_maps) and takes the mods folder
// beside the programs when there is one.
func TestThisPCModFlags(t *testing.T) {
	l := setup.Layout{Root: t.TempDir()}
	base := t.TempDir()
	host := filepath.Join(base, "host")
	flagsOf := func(ini Config) string {
		return strings.Join(newThisPC(IO{}, l, "127.0.0.1", host, ini, &Bookmarks{}, true, true).flags(), " ")
	}
	if f := flagsOf(Config{CustomModsKey: "tm_rules"}); !strings.Contains(f, "--custom-mods=tm_rules") || strings.Contains(f, "--mods=") {
		t.Errorf("custom_mods, no folder: %s", f)
	}
	if err := os.Mkdir(filepath.Join(base, ModsFolderName), 0o755); err != nil {
		t.Fatal(err)
	}
	if f := flagsOf(nil); !strings.Contains(f, "--mods="+filepath.Join(base, "mods")) || strings.Contains(f, "--custom-mods") {
		t.Errorf("the folder, no custom_mods: %s", f)
	}
}
