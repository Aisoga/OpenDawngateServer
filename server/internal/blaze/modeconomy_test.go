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

// A mod with economy and items on a match host from before either (mods, not modeconomy or moditems): createGame goes without the mod, the
// lobby has the finding and START is refused with the text of a host without mods; a host that names all features gets
// the blocks and the lobby has no finding.
func TestModEconomyOldHostRefusesStart(t *testing.T) {
	version := strings.Repeat("c3", 32)
	for _, c := range []struct {
		name     string
		features []string
		lacks    string
	}{
		{"a host from before the economy", modFeatures, gmshost.FeatureModEconomy},
		{"a host from before the items", append([]string{gmshost.FeatureModEconomy}, modFeatures...), gmshost.FeatureModItems},
		{"a host with both", append([]string{gmshost.FeatureModEconomy, gmshost.FeatureModItems}, modFeatures...), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			plays := c.lacks == ""
			ts, host, addr := modServer(t, c.features, func(s *Server, fv fakeModVersions) {
				fv.host["tm_economy"] = mods.Installed{Version: version}
				offered, _ := mods.Offer(filepath.Join("..", "..", "testdata", "mods", "interface2"),
					[]mods.Level{{Name: HostedLevel, Tag: "sm"}}, fv.host, mods.Selection{All: true})
				if len(offered) != 1 {
					t.Fatalf("offered %s", mods.Describe(offered))
				}
				s.Mods, s.TestMod = offered, offered[0]
				fv.clients[netip.MustParseAddr(trustedIP)] = holds(false, "tm_economy", version)
			})
			g := golden.Load(t)
			a := ts.clientFrom("alpha@example.com", trustedIP)
			wantReply(t, "create", a.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Friday")))
			if cg := <-host.created; (cg.Mod != nil && cg.Mod.Economy != nil && cg.Mod.Items) != plays {
				t.Errorf("createGame's mod %+v", cg.Mod)
			}
			a.note(ComponentGameManager, NotifyGameSetupID)
			ua := uiConnect(t, addr, a)
			ua.call(CallLobbyEnter, "")
			const finding = `{"category":"host","message":"This game's match host is an older build that can't play the mod Test Economy."}`
			if st := ua.event(EventLobbyState); strings.Contains(st, finding) == plays {
				t.Errorf("lobby.state's finding: %s", st)
			}
			log := ts.log.String()
			played := `the mod tm_economy ("Test Economy"): the match host lacks ` + c.lacks + `: it isn't played`
			if plays {
				played = `the mod tm_economy ("Test Economy"): the match host plays it`
			}
			if !strings.Contains(log, played) {
				t.Errorf("the log lacks %q:\n%s", played, log)
			}
			if !plays {
				wantError(t, "A starts", a.gm(CmdGameManagerAdvanceGameState,
					golden.Bytes(t, decodeCase(t, g, "advancegamestate_request"))), ErrInvalidGameStateAction)
			}
		})
	}
}
