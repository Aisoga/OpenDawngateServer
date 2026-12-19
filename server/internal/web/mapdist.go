package web

import (
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"dawngate/server/internal/logging"
)

// MapPackagesPath is where dgserver answers the manifest of the map packages it hands out (map delivery): a line
// "<tag> <name> <size> <sha256>" per map. A server that hands out none, or has map delivery off, answers 404 there
// (as a release before it does). MapPackagePrefix + a tag is one package's bundle (mapdist's format). Start-Client
// asks both through the tunnel only, so the bytes come from the gateway whose key the player confirmed.
const (
	MapPackagesPath  = "dawngate/mappkgs.txt"
	MapPackagePrefix = "dawngate/mappkg/"
)

// SkinPackagesPath is skin delivery's list (skindist): a line "<name> <size> <sha256> <version>" per skin the server
// hands out, in its order; 404 when it hands out none or has skin delivery off. SkinPackagePrefix + a skin's name is
// its packed package as a bundle (skindist's format). Through the tunnel only, as the maps.
const (
	SkinPackagesPath  = "dawngate/skinpkgs.txt"
	SkinPackagePrefix = "dawngate/skinpkg/"
)

// ModPackagesPath is mod delivery's list (moddist, MOD6): a line `<id> <size> <sha256> <version> "<title>" "<line>"`
// per mod the server hands out (offered for play and built in its host copy; the two texts Go-quoted, LAUNCHMODS:
// moddist.FormatManifest), in its order; 404 when it hands out none. ModPackagePrefix
// + a mod's id is its folder as a bundle (moddist's format). Through the tunnel only, as the maps and skins.
const (
	ModPackagesPath  = "dawngate/modpkgs.txt"
	ModPackagePrefix = "dawngate/modpkg/"
)

// MapDownloads is how many map packages the HTTP port sends at once; a further request gets 503 (the client tries
// again at its next login). SkinDownloads and ModDownloads are the same for skin packages and mods (each counted
// apart).
const (
	MapDownloads  = 4
	SkinDownloads = 4
	ModDownloads  = 4
)

// Packages are what the HTTP port hands out of one kind: the list's text and a package by its key (a map's tag, a
// skin's name).
type Packages interface {
	Manifest() []byte
	Package(key string) (size int64, write func(io.Writer) error, ok bool)
}

// MapPackages is what the HTTP port hands out of maps (dgserver's mapdist.Served).
type MapPackages = Packages

// mapDist counts the packages being sent.
type mapDist struct {
	once sync.Once
	sem  chan struct{}
}

// distKind is one kind of delivery on the HTTP port.
type distKind struct {
	noun, list, prefix string
	pkgs               Packages
	slots              *mapDist
	max                int
}

func (h *HTTP) mapKind() distKind {
	return distKind{noun: "map", list: MapPackagesPath, prefix: MapPackagePrefix, pkgs: h.Maps, slots: &h.mapDist,
		max: MapDownloads}
}

func (h *HTTP) skinKind() distKind {
	return distKind{noun: "skin", list: SkinPackagesPath, prefix: SkinPackagePrefix, pkgs: h.Skins, slots: &h.skinDist,
		max: SkinDownloads}
}

func (h *HTTP) modKind() distKind {
	return distKind{noun: "mod", list: ModPackagesPath, prefix: ModPackagePrefix, pkgs: h.Mods, slots: &h.modDist,
		max: ModDownloads}
}

// isModDist says whether a request path is mod delivery's.
func isModDist(p string) bool { return isDist(p, ModPackagesPath, ModPackagePrefix) }

// isMapDist says whether a request path is map delivery's.
func isMapDist(p string) bool { return isDist(p, MapPackagesPath, MapPackagePrefix) }

// isSkinDist says whether a request path is skin delivery's.
func isSkinDist(p string) bool { return isDist(p, SkinPackagesPath, SkinPackagePrefix) }

func isDist(p, list, prefix string) bool {
	p = strings.TrimPrefix(p, "/")
	return p == list || strings.HasPrefix(p, prefix)
}

// serveMapDist answers the manifest or a package (GET and HEAD). A package streams with its Content-Length; at most
// MapDownloads at once.
func (h *HTTP) serveMapDist(c net.Conn, peer, method, target string) {
	h.serveDist(c, peer, method, target, h.mapKind())
}

// serveSkinDist answers skin delivery's list or a package, as serveMapDist; at most SkinDownloads at once.
func (h *HTTP) serveSkinDist(c net.Conn, peer, method, target string) {
	h.serveDist(c, peer, method, target, h.skinKind())
}

func (h *HTTP) serveDist(c net.Conn, peer, method, target string, k distKind) {
	const who = "http"
	p := strings.TrimPrefix(urlPath(target), "/")
	head := method == "HEAD"
	reply := func(status, ctype string, body []byte, note string) {
		out := fmt.Sprintf("HTTP/1.1 %s\r\nContent-Type: %s\r\nContent-Length: %d\r\nConnection: close\r\n\r\n", status, ctype, len(body))
		if !head {
			out += string(body)
		}
		c.Write([]byte(out))
		h.Log.Logf(who, "%s %s %s -> %s%s", peer, method, target, status, note)
	}
	if method != "GET" && !head {
		reply("405 Method Not Allowed", "text/plain", []byte("GET only\n"), "")
		return
	}
	if p == k.list {
		body := k.pkgs.Manifest()
		reply("200 OK", "text/plain", body, fmt.Sprintf(", %d bytes (the %s packages' list)", len(body), k.noun))
		return
	}
	key := strings.TrimPrefix(p, k.prefix)
	size, write, ok := k.pkgs.Package(key)
	if !ok {
		reply("404 Not Found", "text/plain", []byte("This server doesn't hand out that "+k.noun+".\n"), "")
		return
	}
	k.slots.once.Do(func() { k.slots.sem = make(chan struct{}, k.max) })
	select {
	case k.slots.sem <- struct{}{}:
		defer func() { <-k.slots.sem }()
	default:
		reply("503 Service Unavailable", "text/plain", []byte("Busy handing out "+k.noun+"s; try again later.\n"), " (busy)")
		return
	}
	out := fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Type: application/octet-stream\r\nContent-Length: %d\r\nConnection: close\r\n\r\n", size)
	if _, err := c.Write([]byte(out)); err != nil || head {
		return
	}
	h.Log.Logf(who, "%s GET %s -> 200 OK, sending the %s package (%d bytes)", peer, target, k.noun, size)
	if err := write(deadlineWriter{c}); err != nil {
		h.Log.Logf(who, "%s the %s package %s: %s: %v", peer, k.noun, key, logging.ErrName(err), err)
		return
	}
	h.Log.Logf(who, "%s the %s package %s sent (%d bytes)", peer, k.noun, key, size)
}

// deadlineWriter gives every write a minute: a client that stops reading frees its slot.
type deadlineWriter struct{ c net.Conn }

func (w deadlineWriter) Write(b []byte) (int, error) {
	w.c.SetWriteDeadline(time.Now().Add(time.Minute))
	return w.c.Write(b)
}
