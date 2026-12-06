package tunnel

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/logging"
	"dawngate/server/internal/setup/skinset"
)

// TestSessionHelloSkins pins the version 5 session hello (the skin guard): version 4's fields, then the skins' count
// and per skin its name and version; nil skins 0xFF (none named), an empty list 0; the reader's bounds (too many, a
// name that isn't a skin name, a long name, a name twice, a cut hello) refuse the hello.
func TestSessionHelloSkins(t *testing.T) {
	var v [32]byte
	for i := range v {
		v[i] = byte(0xA0 + i%16)
	}
	k := InstalledSkin{Name: "kindra_kit", Version: v}
	h := sessionHello{ver: skinsVersion, tunnelIP: [4]byte{127, 0, 0, 1}, release: "v1", skins: []InstalledSkin{k}}
	want := "4447544e" + "0501" + "7f000001" + "0000000000000000" + "00000000000000000000000000000000" + "027631" + "ff" +
		"0000" + "01" + "0a" + hex.EncodeToString([]byte("kindra_kit")) + hex.EncodeToString(v[:])
	if got := hex.EncodeToString(h.encode()); got != want {
		t.Errorf("encode = %s\nwant     %s", got, want)
	}
	// with maps and a ticket the skins come after the ticket
	withMaps := sessionHello{ver: skinsVersion, release: "v1", maps: []InstalledMap{{Archive: "zz_A.snap"}}, ticket: []byte("tk"),
		skins: []InstalledSkin{k}}
	if b := withMaps.encode(); !bytes.HasSuffix(b, append([]byte("tk\x01\x0akindra_kit"), v[:]...)) {
		t.Errorf("maps and a ticket: %x", b)
	}
	for _, h := range []sessionHello{h, withMaps, {ver: skinsVersion, release: "v1"}, {ver: skinsVersion, release: "v1", skins: []InstalledSkin{}}} {
		r := bytes.NewReader(h.encode())
		ver, kind, err := readHello(r)
		if err != nil || ver != skinsVersion || kind != kindSession {
			t.Fatalf("readHello = %d, %d, %v", ver, kind, err)
		}
		back, err := readSessionHello(r, ver)
		if err != nil || !reflect.DeepEqual(back, h) || r.Len() != 0 {
			t.Errorf("readSessionHello = %+v, %v; want %+v", back, err, h)
		}
	}
	if b := (sessionHello{ver: skinsVersion}).encode(); b[len(b)-1] != skinsNotNamed {
		t.Errorf("nil skins: %x", b)
	}
	many := make([]InstalledSkin, MaxHelloSkins+3)
	for i := range many {
		many[i].Name = "kindra_x"
	}
	if b := (sessionHello{ver: skinsVersion, skins: many}).encode(); int(b[6+28+1+1+2]) != MaxHelloSkins {
		t.Errorf("too many skins written: count %d", b[6+28+1+1+2])
	}
	// the reader: the head of a version 5 hello without maps and ticket, then the skins' bytes
	head := sessionHello{ver: skinsVersion, release: "v1"}.encode()
	head = head[:len(head)-1]
	entry := func(name string) []byte { return append(append([]byte{byte(len(name))}, name...), v[:]...) }
	for what, tail := range map[string][]byte{
		"too many":           {MaxHelloSkins + 1},
		"a bad name":         append([]byte{1}, entry("Kindra Kit")...),
		"a path":             append([]byte{1}, entry("../kindra")...),
		"two underscores":    append([]byte{1}, entry("kindra__kit")...),
		"too long":           append([]byte{1}, entry("kindra_"+strings.Repeat("x", 42))...),
		"an empty name":      append([]byte{1}, entry("")...),
		"twice":              append(append([]byte{2}, entry("kindra_kit")...), entry("kindra_kit")...),
		"cut in the version": append([]byte{1}, entry("kindra_kit")[:20]...),
		"cut before a skin":  {2},
	} {
		r := bytes.NewReader(append(append([]byte{}, head...), tail...))
		ver, _, _ := readHello(r)
		if _, err := readSessionHello(r, ver); err == nil {
			t.Errorf("%s: the hello was read", what)
		}
	}
	// 48 characters is the longest name
	r := bytes.NewReader(append(append(append([]byte{}, head...), 1), entry("kindra_"+strings.Repeat("x", 41))...))
	ver, _, _ := readHello(r)
	if back, err := readSessionHello(r, ver); err != nil || len(back.skins) != 1 {
		t.Errorf("a 48-character name: %+v, %v", back.skins, err)
	}
	// version 4 and earlier name none
	r = bytes.NewReader(sessionHello{ver: awayHelloVersion, release: "v1", skins: []InstalledSkin{k}}.encode())
	ver, _, _ = readHello(r)
	if back, err := readSessionHello(r, ver); err != nil || back.skins != nil || r.Len() != 0 {
		t.Errorf("version 4: %+v, %v", back, err)
	}
}

// TestReadInstalledSkins: a copy's record as the hello's list (valid names and versions once each, at most
// MaxHelloSkins); a copy without a record, or with one that doesn't read, holds none (an empty list, not nil).
func TestReadInstalledSkins(t *testing.T) {
	copy := t.TempDir()
	if got := ReadInstalledSkins(copy); got == nil || len(got) != 0 {
		t.Errorf("no record: %#v", got)
	}
	ember, mistress := sha256.Sum256([]byte("ember")), sha256.Sum256([]byte("mistress"))
	set := skinset.Set{Skins: []skinset.Skin{{Name: "kindra_kit", Version: hex.EncodeToString(ember[:])},
		{Name: "kindra_swap", Version: hex.EncodeToString(mistress[:])}}}
	if err := os.MkdirAll(filepath.Join(copy, "game"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := skinset.WriteCopy(copy, set); err != nil {
		t.Fatal(err)
	}
	want := []InstalledSkin{{Name: "kindra_kit", Version: ember}, {Name: "kindra_swap", Version: mistress}}
	if got := ReadInstalledSkins(copy); !reflect.DeepEqual(got, want) {
		t.Errorf("ReadInstalledSkins = %+v", got)
	}
	if w := SkinsWords(want); w != "kindra_kit "+hex.EncodeToString(ember[:8])+", kindra_swap "+
		hex.EncodeToString(mistress[:8]) || SkinsWords(nil) != "none" {
		t.Errorf("SkinsWords = %q", w)
	}
	// SkinsOf leaves out a bad name, a bad version and a second entry of a name, and caps the list
	odd := skinset.Set{Skins: []skinset.Skin{{Name: "Bad Name", Version: hex.EncodeToString(ember[:])},
		{Name: "kindra_a", Version: "abc"}, {Name: "kindra_b", Version: hex.EncodeToString(ember[:])},
		{Name: "kindra_b", Version: hex.EncodeToString(mistress[:])}}}
	if got := SkinsOf(odd); len(got) != 1 || got[0].Name != "kindra_b" || got[0].Version != ember {
		t.Errorf("SkinsOf(odd) = %+v", got)
	}
	var big skinset.Set
	for i := 0; i < MaxHelloSkins+5; i++ {
		big.Skins = append(big.Skins, skinset.Skin{Name: "kindra_" + strings.Repeat("a", i%40+1) + string(rune('a'+i/40)),
			Version: hex.EncodeToString(ember[:])})
	}
	if got := SkinsOf(big); len(got) != MaxHelloSkins {
		t.Errorf("SkinsOf(big): %d skins", len(got))
	}
	// a record that doesn't read holds none
	if err := os.WriteFile(skinset.RecordPath(copy), []byte("not a record\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ReadInstalledSkins(copy); got == nil || len(got) != 0 {
		t.Errorf("a broken record: %#v", got)
	}
}

// TestTunnelSkins: a client that reads away and home names its skins in a version 5 hello, which Addr.Skins gives the
// services (taken up again: the new hello's); a client without OnAway (dgserver's --tunnel-client) says version 3 and
// names none; against a gateway of a release before the skin guard the client says version 4 again (no skins).
func TestTunnelSkins(t *testing.T) {
	buf := &syncBuf{}
	g, _ := startGatewayWith(t, buf, func(g *Gateway) { g.Version = "rel-A" })
	ember := InstalledSkin{Name: "kindra_kit", Version: sha256.Sum256([]byte("ember"))}
	newClient := func(gw *Gateway, log *syncBuf, skins []InstalledSkin, away bool) *Client {
		c := &Client{Gateway: gw.Addr(), Pin: gw.Identity.Pin, TunnelIP: net.ParseIP(tunIP), DialIP: net.ParseIP(peerIP),
			External: true, Release: "rel-A", Maps: []InstalledMap{}, Skins: skins}
		if log != nil {
			c.Log = logging.New(log)
		}
		if away {
			c.OnAway = func(int, Away) {}
		}
		return c
	}
	cbuf := &syncBuf{}
	c := newClient(g, cbuf, []InstalledSkin{ember}, true)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	s := c.session(time.Second)
	a := gatewayAddr(g, s.id)
	if skins, named := a.Skins(); !named || !reflect.DeepEqual(skins, []InstalledSkin{ember}) {
		t.Errorf("Skins() = %+v, %v", skins, named)
	}
	if !a.TakesAway() {
		t.Error("a version 5 session doesn't take away messages")
	}
	c.Close()
	// taken up again with another list
	other := InstalledSkin{Name: "kindra_kit", Version: sha256.Sum256([]byte("other"))}
	if st := rawHello(t, g, sessionHello{ver: skinsVersion, tunnelIP: [4]byte{127, 0, 0, 1}, resumeID: s.id, resumeToken: s.token,
		release: "rel-A", skins: []InstalledSkin{other}}.encode()); st != StatusOK {
		t.Fatalf("taken up again: %s", StatusText(st))
	}
	if skins, _ := gatewayAddr(g, s.id).Skins(); len(skins) != 1 || skins[0] != other {
		t.Errorf("taken up again: Skins() = %+v", skins)
	}
	// an empty list is named; nil Skins names none; no OnAway: version 3, none
	for _, cs := range []struct {
		what  string
		skins []InstalledSkin
		away  bool
		named bool
	}{{"empty", []InstalledSkin{}, true, true}, {"nil", nil, true, false}, {"no OnAway", []InstalledSkin{ember}, false, false}} {
		c := newClient(g, nil, cs.skins, cs.away)
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		if skins, named := gatewayAddr(g, c.session(time.Second).id).Skins(); named != cs.named || len(skins) != 0 {
			t.Errorf("%s: Skins() = %+v, %v", cs.what, skins, named)
		}
		c.Close()
	}
	if !buf.waitFor(3*time.Second, "skins kindra_kit "+ember.Short(), "skins none",
		"skins not named (it holds none)", "skins not named (a Start-Client from before the skin guard: it holds none)") ||
		!cbuf.waitFor(3*time.Second, "its skins named: kindra_kit "+ember.Short()) {
		t.Errorf("the logs:\ngateway %s\nclient %s", buf.String(), cbuf.String())
	}
	if _, named := (&Addr{}).Skins(); named {
		t.Error("an address without a session names skins")
	}
	if skins, named := FakeSessionSkinsAddr(net.ParseIP(tunIP), 1, "x", true, []InstalledSkin{ember}).Skins(); !named || len(skins) != 1 {
		t.Error("FakeSessionSkinsAddr")
	}

	// a gateway of a release before the skin guard: version 4 again, the away messages kept
	buf2, obuf := &syncBuf{}, &syncBuf{}
	old, _ := startGatewayWith(t, buf2, func(g *Gateway) { g.Version = "rel-A"; g.maxSessionHello = awayHelloVersion })
	oc := newClient(old, obuf, []InstalledSkin{ember}, true)
	if err := oc.Start(); err != nil {
		t.Fatalf("an older gateway: %v", err)
	}
	defer oc.Close()
	oa := gatewayAddr(old, oc.session(time.Second).id)
	if _, named := oa.Skins(); named || !oa.TakesAway() {
		t.Errorf("an older gateway: skins named %v, takes away %v", named, oa.TakesAway())
	}
	if !obuf.waitFor(3*time.Second, "takes no skin list (a release before it): session hello version 4", "its skins named: none (session hello version 4)") ||
		!buf2.waitFor(3*time.Second, "tunnel version 5 not supported") {
		t.Errorf("the logs:\nclient %s\ngateway %s", obuf.String(), buf2.String())
	}
}
