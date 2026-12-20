package blaze

import (
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/golden"
	"dawngate/server/internal/mods"
)

// A mod that sells permanent stats on a match host that plays the economy and the items blocks but not them: createGame goes without the
// whole mod, the log names the feature and START is refused; a host that names the feature gets the block.
func TestModPermanentOldHostRefusesStart(t *testing.T) {
	version := strings.Repeat("c5", 32)
	economy := append([]string{gmshost.FeatureModEconomy, gmshost.FeatureModItems}, modFeatures...)
	for _, c := range []struct {
		name     string
		features []string
		plays    bool
	}{
		{"a host from before the member", economy, false},
		{"a host with it", append([]string{gmshost.FeatureModPermanent}, economy...), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			ts, host, _ := modServer(t, c.features, func(s *Server, fv fakeModVersions) {
				fv.host["tm_permanent"] = mods.Installed{Version: version}
				offered, _ := mods.Offer(filepath.Join("..", "..", "testdata", "mods", "permanent"),
					[]mods.Level{{Name: HostedLevel, Tag: "sm"}}, fv.host, mods.Selection{All: true})
				if len(offered) != 1 {
					t.Fatalf("offered %s", mods.Describe(offered))
				}
				s.Mods, s.TestMod = offered, offered[0]
				fv.clients[netip.MustParseAddr(trustedIP)] = holds(false, "tm_permanent", version)
			})
			g := golden.Load(t)
			a := ts.clientFrom("alpha@example.com", trustedIP)
			wantReply(t, "create", a.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Friday")))
			if cg := <-host.created; (cg.Mod != nil && cg.Mod.Economy.PermanentStats != nil) != c.plays {
				t.Errorf("createGame's mod %+v", cg.Mod)
			}
			a.note(ComponentGameManager, NotifyGameSetupID)
			log := ts.log.String()
			want := `the mod tm_permanent ("Test Permanent Stats"): the match host lacks modpermanent: it isn't played`
			if c.plays {
				want = `the mod tm_permanent ("Test Permanent Stats"): the match host plays it`
			}
			if !strings.Contains(log, want) {
				t.Errorf("the log lacks %q:\n%s", want, log)
			}
			if !c.plays {
				wantError(t, "A starts", a.gm(CmdGameManagerAdvanceGameState,
					golden.Bytes(t, decodeCase(t, g, "advancegamestate_request"))), ErrInvalidGameStateAction)
			}
		})
	}
}
