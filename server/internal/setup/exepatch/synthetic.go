package exepatch

import (
	"bytes"
	"encoding/binary"
)

// --- a synthetic exe: build 854's section layout and original bytes at every patched place, zeros elsewhere

type secSpec struct {
	name                   string
	va, vsize, raw, rawLen uint32
}

var synthSections = []secSpec{
	{".text", 0x1000, 0xDAA0FB, 0x400, 0xDAA200},
	{".rdata", 0xDAC000, 0x22CCC5, 0xDAA600, 0x22CE00},
	{".data", 0xFD9000, 0x826F00, 0xFD7400, 0xAF400},
	{".tls", 0x1800000, 0x39, 0x1086800, 0x200},
	{".rsrc", 0x1801000, 0x82338, 0x1086A00, 0x82400},
}

// The synthetic certificate: build 854's security directory (EA's Authenticode certificate ends the file), only its
// WIN_CERTIFICATE header (length, revision 2.0, PKCS#7) filled in.
const synthCertAt, synthCertLen = 0x1108E00, 0x1910

func synthOffset(va uint32) int {
	rva := va - ImageBase
	for _, s := range synthSections {
		if rva >= s.va && rva < s.va+s.rawLen {
			return int(rva - s.va + s.raw)
		}
	}
	panic("no section")
}

// SyntheticExe is a stand-in for the build-854 exe in tests without the game (this package's and the
// setup's): build 854's section layout, SizeOfImage and certificate directory, and its original bytes at every place
// Patch reads or writes, zeros elsewhere (17.9 MB; the same bytes as the Python patcher's tests' synthetic_exe). Patch, Describe, State and PatchFile (with FileOptions.BaseSHA256 set to its SHA-256) take it like the
// real exe. It is not a program.
func SyntheticExe() []byte {
	b := make([]byte, synthCertAt+synthCertLen)
	b[0], b[1] = 'M', 'Z'
	const pe = 0x80
	binary.LittleEndian.PutUint32(b[0x3C:], pe)
	copy(b[pe:], "PE\x00\x00")
	fh := pe + 4
	binary.LittleEndian.PutUint16(b[fh:], 0x14C)
	binary.LittleEndian.PutUint16(b[fh+2:], uint16(len(synthSections)))
	binary.LittleEndian.PutUint16(b[fh+16:], 0xE0)
	binary.LittleEndian.PutUint16(b[fh+18:], charBuild)
	opt := fh + 20
	binary.LittleEndian.PutUint16(b[opt:], 0x10B)
	binary.LittleEndian.PutUint32(b[opt+4:], 0xDAA200) // SizeOfCode
	binary.LittleEndian.PutUint32(b[opt+28:], ImageBase)
	binary.LittleEndian.PutUint32(b[opt+32:], 0x1000)
	binary.LittleEndian.PutUint32(b[opt+36:], 0x200)
	binary.LittleEndian.PutUint32(b[opt+56:], 0x1884000) // SizeOfImage
	binary.LittleEndian.PutUint32(b[opt+60:], 0x400)     // SizeOfHeaders
	binary.LittleEndian.PutUint16(b[opt+70:], 0x8100)
	binary.LittleEndian.PutUint32(b[opt+92:], 16) // NumberOfRvaAndSizes
	binary.LittleEndian.PutUint32(b[opt+96+8*securityDir:], synthCertAt)
	binary.LittleEndian.PutUint32(b[opt+96+8*securityDir+4:], synthCertLen)
	binary.LittleEndian.PutUint32(b[synthCertAt:], synthCertLen)
	binary.LittleEndian.PutUint32(b[synthCertAt+4:], 0x00020200)
	for i, s := range synthSections {
		h := opt + 0xE0 + i*40
		copy(b[h:], s.name)
		binary.LittleEndian.PutUint32(b[h+8:], s.vsize)
		binary.LittleEndian.PutUint32(b[h+12:], s.va)
		binary.LittleEndian.PutUint32(b[h+16:], s.rawLen)
		binary.LittleEndian.PutUint32(b[h+20:], s.raw)
		if s.name == ".tls" {
			binary.LittleEndian.PutUint32(b[h+36:], 0xC0000040) // initialised data, read, write
		}
	}
	put := func(va uint32, data []byte) { copy(b[synthOffset(va):], data) }
	put(otg3Entry+0x180, []byte("OTG3 Certificate Authority\x00"))
	put(otg3KeyInfo, append(append(append(le32(0x80), le32(otg3Modulus)...), le32(1)...), 3))
	put(otg3Modulus, append(bytes.Clone(otg3ModulusHead), bytes.Repeat([]byte{0xA7}, 120)...))
	put(otg3Flags, le32(1))
	put(redirectorHost, redirectorOrig)
	put(noupnpStrstr, noupnpStrstrOrig)
	put(noupnpJnz, noupnpJnzOrig)
	put(upnpDisc, upnpDiscOrig)
	for _, va := range bindCalls {
		put(va, callBind)
	}
	put(bindThunk, jmpBind)
	put(raknetLoopback, raknetLoopbackOrig)
	put(raknetLoopbackPtr, le32(raknetLoopback))
	for _, f := range dataFolders {
		put(f.va, wide(f.name))
	}
	put(preloadCount, preloadCountOrig)
	put(mapLoop, mapLoopOrig)
	put(mapMiss, mapMissOrig)
	put(mapFound, mapFoundOrig)
	put(mapResume, mapResumeOrig)
	for _, va := range heapLockSites {
		put(va, heapLocksOrig)
	}
	put(numFmtFormat, numFmtFormatOrig)
	put(numFmtStep, numFmtStepOrig)
	put(numFmt1e15, numFmt1e15Value)
	put(averagesBlock, averagesOrig)
	put(profileReloadSite, profileReloadOrig)
	for _, f := range fadeSites {
		put(f.va, f.orig)
	}
	put(ratingSite1, ratingSite1Orig)
	put(ratingSite2, append(bytes.Clone(ratingSite2Orig), ratingNext2...))
	for _, s := range append(dragGrabSites(), dragOptionsSites()...) {
		put(s.va, s.orig)
	}
	put(optTable, optTableFirst)
	for _, s := range ownershipSites() {
		put(s.va, s.orig)
	}
	put(skinRowSite, skinRowOrig)
	for _, s := range allShapersSites {
		put(s.va, s.orig)
	}
	put(quietBalanceSite, quietBalanceOrig)
	for _, s := range monitorSites() {
		put(s.va, s.orig)
	}
	put(fitSite, fitOrig)
	put(framePaceSiteVA, framePaceSiteOrig)
	put(fpsSite, fpsSiteOrig)
	for _, p := range append(append(append(pausePatches(), rankGatePatches()...), rankPipsPatches()...), shopSetsPatches()...) {
		for _, s := range p.sites {
			put(s.va, s.orig)
		}
	}
	return b
}
