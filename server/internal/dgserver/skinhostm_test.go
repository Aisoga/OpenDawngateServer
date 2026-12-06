package dgserver

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/content"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/golden"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/setup/skinset"
)

// SKINHOSTM: the host machine's report of its copy's skins (agentSkins, --test-agent-skins) and the main server's own
// versions for the registration's line (skinGuard → Manager.SetServerSkins).

type skinLog struct{ strings.Builder }

func (b *skinLog) Write(p []byte) (int, error) { return b.Builder.Write(p) }

func hostCopy(t *testing.T) string {
	t.Helper()
	host := filepath.Join(t.TempDir(), "Dawngate")
	if err := os.MkdirAll(filepath.Join(host, "game"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(host, "game", "Dawngate.exe"), []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	return host
}

func ver(s string) string { v := sha256.Sum256([]byte(s)); return hex.EncodeToString(v[:]) }

// The agent names its copy's record, read at each registration (a restart with another set names that one); no
// record: none, with a line; --test-agent-skins only ever names less.
func TestAgentSkins(t *testing.T) {
	host := hostCopy(t)
	buf := &skinLog{}
	ag := &gmshost.Agent{Log: logging.New(buf)}
	cfg := config{gmsDir: host}
	report := cfg.agentSkins(ag)
	if got := report(); got != nil || !strings.Contains(buf.String(), "has no record of its skins: set up before it existed: none named to the main server") {
		t.Errorf("no record: %v\n%s", got, buf.String())
	}
	set := skinset.Set{Skins: []skinset.Skin{{Name: "fixture_ember", Version: ver("ember")}, {Name: "fixture_ash", Version: ver("ash")}}}
	if err := skinset.WriteCopy(host, set); err != nil {
		t.Fatal(err)
	}
	want := []gmshost.OfferedSkin{{Name: "fixture_ember", Version: ver("ember")}, {Name: "fixture_ash", Version: ver("ash")}}
	if got := report(); !reflect.DeepEqual(got, want) {
		t.Errorf("the record: %v", got)
	}
	if err := skinset.WriteCopy(host, skinset.Set{Skins: set.Skins[:1]}); err != nil { // another set at the next start
		t.Fatal(err)
	}
	if got := report(); !reflect.DeepEqual(got, want[:1]) {
		t.Errorf("the second record: %v", got)
	}
	if err := os.WriteFile(skinset.RecordPath(host), []byte("broken\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := report(); got != nil || !strings.Contains(buf.String(), "doesn't read") {
		t.Errorf("a broken record: %v\n%s", got, buf.String())
	}

	// the test aid
	if err := skinset.WriteCopy(host, set); err != nil {
		t.Fatal(err)
	}
	cfg.regions.testAgentSkins = "fixture_ash=other,fixture_none"
	got := cfg.agentSkins(ag)()
	if len(got) != 2 || got[0] != want[0] || got[1].Name != "fixture_ash" || got[1].Version == want[1].Version ||
		!skinset.ValidVersion(got[1].Version) {
		t.Errorf("--test-agent-skins other: %v", got)
	}
	if !strings.Contains(buf.String(), `TEST: --test-agent-skins "fixture_ash=other,fixture_none" (a test aid): the main server is `+
		`told fixture_ash as version `) || !strings.Contains(buf.String(), "fixture_none isn't in the record (ignored)") {
		t.Errorf("the test aid's line:\n%s", buf.String())
	}
	cfg.regions.testAgentSkins = "fixture_ember"
	if got := cfg.agentSkins(ag)(); !reflect.DeepEqual(got, want[1:]) {
		t.Errorf("--test-agent-skins left out: %v", got)
	}
	cfg.regions.testAgentSkins = "none"
	if got := cfg.agentSkins(ag)(); got != nil {
		t.Errorf("--test-agent-skins none: %v", got)
	}
	if err := (config{regions: regionFlags{testAgentSkins: "none"}}).agentLink(&gmshost.Agent{}); err == nil {
		t.Error("--test-agent-skins without --agent-tls taken")
	}
}

// The main server tells its host manager the skins it offers with its versions (the host copy's record): the ones a
// host machine's registration is compared with.
func TestSkinGuardServerSkins(t *testing.T) {
	c, err := content.Build(filepath.Join(golden.Dir(), "assetdata"))
	if err != nil {
		t.Fatal(err)
	}
	var shaper string
	for _, it := range c.Items {
		if it.ItemType == content.ItemShaper && !it.TestingOnly && it.Asset != "" {
			shaper = it.Shaper
			break
		}
	}
	if err := c.AddCustomSkins([]content.CustomSkin{{Name: "fixture_ember", Shaper: shaper, CatalogID: content.SkinCatalogID("fixture_ember")}}); err != nil {
		t.Fatal(err)
	}
	host := hostCopy(t)
	if err := skinset.WriteCopy(host, skinset.Set{Skins: []skinset.Skin{{Name: "fixture_ember", Version: ver("ember")},
		{Name: "fixture_other", Version: ver("other")}}}); err != nil {
		t.Fatal(err)
	}
	m := gmshost.NewManager(gmshost.Config{})
	bz := &blaze.Server{Content: c, Hosts: m}
	if err := (config{gmsDir: host}).skinGuard(bz, c); err != nil {
		t.Fatal(err)
	}
	if got := m.ServerSkins(); !reflect.DeepEqual(got, []gmshost.OfferedSkin{{Name: "fixture_ember", Version: ver("ember")}}) {
		t.Errorf("ServerSkins = %v", got)
	}
}
