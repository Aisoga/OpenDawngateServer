package blaze

import (
	"fmt"
	"testing"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/store"
)

// A full match from its start to the store, with nothing replaced: fern is new by the store's count, the start keeps
// her, persist asks newPlayerBonusLocked itself, everyone is paid the bonus, and the match has the record. The same
// match with her sprout hidden pays none.
func TestNewPlayerMatchPays(t *testing.T) {
	for _, hidden := range []bool{false, true} {
		t.Run(fmt.Sprintf("hidden %v", hidden), func(t *testing.T) {
			es := newEarnServer(t, func(s *Server) { s.NewPlayers = NewPlayers{Games: 1, Bonus: 1} })
			s := es.s
			fern := es.client("fern@example.com")
			tcs := []*tcpClient{fern}
			for i := range 9 {
				tcs = append(tcs, es.client(fmt.Sprintf("p%d@example.com", i)))
			}
			playedFull(t, es.tcpServer, 1, tcs[1:]...)

			hg := es.game(gmshost.ModeCustom, tcs...)
			hg.custom = &customLobby{started: true, browsable: true}
			for i, hp := range hg.players {
				hp.index, hp.atStart = i, true
				setIn(&hg.custom.newPlayers.agreed, hp.p.ID, i > 0)
			}
			setIn(&hg.custom.newPlayers.hidden, fern.id, hidden)
			hg.lockNewPlayers()
			hg.keepNewPlayersLocked()
			hg.mu.Unlock()

			before := map[int64]uint32{}
			var others []int64
			for _, tc := range tcs {
				before[tc.id] = es.account(tc).PC
				if tc != fern {
					others = append(others, tc.id)
				}
			}
			f := finish30(1)
			hg.persist(nil, f)
			m, found, err := s.Store.Match(hg.storeMatch(hg.historyMatch(f)))
			if err != nil || !found {
				t.Fatalf("the match isn't stored: %v", err)
			}

			record := store.NewPlayers{New: []int64{fern.id}, Agreed: others}
			if hidden {
				record = store.NewPlayers{Hidden: []int64{fern.id}, Agreed: others}
			}
			if m.NewPlayers != record.Record() {
				t.Errorf("the record %s, want %s", m.NewPlayers, record.Record())
			}
			for i, tc := range tcs { // 30 minutes at 5, the win's 50, the first win's 120
				own := uint32(320)
				if i%2 == 1 {
					own = 150
				}
				want, rows := 2*own, 2
				if hidden {
					want, rows = own, 1
				}
				a := es.account(tc)
				ledger := waypointRows(t, s, a.UserID)
				if a.PC-before[tc.id] != want || len(ledger) != rows || m.Seats[i].PersonaID != tc.id || m.Seats[i].Earned.Waypoints != want {
					t.Errorf("%s: paid %d in %d rows, seat %+v; want %d in %d", tc.name, a.PC-before[tc.id], len(ledger), m.Seats[i], want, rows)
				}
				if !hidden && len(ledger) == 2 && (ledger[0].Delta != int64(own) || ledger[0].Ref != s.gameRef(1)+newPlayerRefSuffix) {
					t.Errorf("%s: the bonus's row %+v", tc.name, ledger[0])
				}
			}
			if s.isNewPlayer(es.account(fern).UserID) {
				t.Error("fern is still new after her first full match")
			}
		})
	}
}
