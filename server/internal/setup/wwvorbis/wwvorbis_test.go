package wwvorbis

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"dawngate/server/internal/setup/depot"
	"dawngate/server/internal/setup/testgame"
)

func TestOggChecksum(t *testing.T) {
	// CRC-32 with 0x04C11DB7, start 0, no reflection, no final XOR: CRC-32/CKSUM's check value without its XOR
	if got := oggChecksum([]byte("123456789")); got != 0x89A1897F {
		t.Fatalf("checksum %08X, want 89A1897F", got)
	}
}

func TestBits(t *testing.T) {
	fields := []struct {
		v uint32
		n int
	}{{1, 1}, {5, 3}, {0x3FF, 10}, {0, 0}, {0xDEADBEEF, 32}, {0x12, 5}, {0x564342, 24}, {7, 4}}
	var w bitWriter
	for _, f := range fields {
		w.write(f.v, f.n)
	}
	r := &bitReader{b: w.b}
	for _, f := range fields {
		want := f.v
		if f.n < 32 {
			want &= 1<<f.n - 1
		}
		if got, err := r.read(f.n); err != nil || got != want {
			t.Fatalf("read %d bits: %X, %v; want %X", f.n, got, err, want)
		}
	}
	if _, err := r.read(8); err == nil {
		t.Fatal("a read past the end passed")
	}
	// LSB first: 1 then 5 (101) is 0b1011 in the first byte
	var x bitWriter
	x.write(1, 1)
	x.write(5, 3)
	if x.b[0] != 0x0B {
		t.Fatalf("first byte %02X, want 0B", x.b[0])
	}
}

func TestLibrary(t *testing.T) {
	sum := sha256.Sum256(standardBooks)
	if hex.EncodeToString(sum[:]) != "442e9442aad0bbd263df4d721d6747a74d440c899978b1fab984bcbf455fd592" {
		t.Fatal("the embedded codebook library isn't ww2ogg's packed_codebooks.bin")
	}
	if library().count() != 598 {
		t.Fatalf("%d books", library().count())
	}
	for i := 0; i < library().count(); i++ { // every book rebuilds and uses exactly its bytes
		var w bitWriter
		if _, err := library().rebuild(i, &w); err != nil {
			t.Fatal(err)
		}
		if len(w.b) < 10 || w.b[0] != 0x42 || w.b[1] != 0x43 || w.b[2] != 0x56 {
			t.Fatalf("book %d: %X", i, w.b[:min(10, len(w.b))])
		}
	}
	var w bitWriter
	if _, err := library().rebuild(library().count(), &w); err == nil {
		t.Fatal("a book past the library passed")
	}
}

// packedBook is a library book with the given codeword lengths (unordered, not sparse, no lookup table).
func packedBook(lengths ...uint32) []byte {
	var w bitWriter
	w.write(1, 4) // dimensions
	w.write(uint32(len(lengths)), 14)
	w.write(0, 1) // not ordered
	w.write(5, 3) // lengths in 5 bits
	w.write(0, 1) // not sparse
	for _, l := range lengths {
		w.write(l-1, 5)
	}
	w.write(0, 1) // no lookup
	return w.b
}

func TestBookTree(t *testing.T) {
	for _, c := range []struct {
		lengths []uint32
		ok      bool
	}{{[]uint32{1, 2, 2}, true}, {[]uint32{2, 2, 2, 2}, true}, {[]uint32{7}, true},
		{[]uint32{1, 2}, false}, {[]uint32{1, 1, 1}, false}, {[]uint32{2, 2, 2}, false}} {
		var w bitWriter
		_, err := rebuildBook(&bitReader{b: packedBook(c.lengths...)}, &w)
		if (err == nil) != c.ok {
			t.Errorf("lengths %v: %v", c.lengths, err)
		}
	}
}

func TestQuantvals(t *testing.T) {
	for _, c := range []struct{ entries, dims, want uint32 }{{81, 4, 3}, {625, 4, 5}, {289, 2, 17}, {13, 1, 13}, {1641, 4, 6}} {
		if got, err := quantvals(c.entries, c.dims); err != nil || got != c.want {
			t.Errorf("quantvals(%d, %d) = %d, %v; want %d", c.entries, c.dims, got, err, c.want)
		}
	}
}

func TestOggPages(t *testing.T) {
	o := newOggWriter(7)
	o.packet([]byte{1, 2, 3}, 0)
	o.flush(false)
	big := bytes.Repeat([]byte{9}, 255*300) // a packet over two pages
	o.packet(big, 100)
	o.packet([]byte{4}, 200)
	o.flush(true)
	pages := readPages(t, o.out)
	if len(pages) != 3 {
		t.Fatalf("%d pages", len(pages))
	}
	if pages[0].flags != oggFirst || pages[1].flags != 0 || pages[2].flags != oggContinued|oggLast {
		t.Fatalf("flags %d %d %d", pages[0].flags, pages[1].flags, pages[2].flags)
	}
	if pages[1].granule != -1 || pages[2].granule != 200 {
		t.Fatalf("granules %d %d", pages[1].granule, pages[2].granule)
	}
	if got := packetsOf(pages); len(got) != 3 || !bytes.Equal(got[1], big) || !bytes.Equal(got[2], []byte{4}) {
		t.Fatalf("packets back: %d", len(got))
	}
	// a packet whose last segment fills a page: the next packet starts a page that isn't a continuation
	o = newOggWriter(7)
	o.packet(bytes.Repeat([]byte{1}, 254*255), 1) // 254 segments of 255 and an empty one: 255 segments
	o.packet([]byte{2}, 2)
	o.flush(true)
	pages = readPages(t, o.out)
	if len(pages) != 2 || pages[1].flags != oggLast || pages[0].granule != 1 {
		t.Fatalf("pages %+v", pages)
	}
}

type oggPage struct {
	flags   byte
	granule int64
	seq     uint32
	segs    []byte
	body    []byte
}

// readPages parses an Ogg stream and checks every page's checksum and sequence.
func readPages(t *testing.T, b []byte) []oggPage {
	t.Helper()
	var pages []oggPage
	for off := 0; off < len(b); {
		if off+27 > len(b) || string(b[off:off+4]) != "OggS" || b[off+4] != 0 {
			t.Fatalf("no page at %d", off)
		}
		n := int(b[off+26])
		head := 27 + n
		size := 0
		for _, s := range b[off+27 : off+head] {
			size += int(s)
		}
		page := append([]byte(nil), b[off:off+head+size]...)
		want := binary.LittleEndian.Uint32(page[22:])
		binary.LittleEndian.PutUint32(page[22:], 0)
		if got := oggChecksum(page); got != want {
			t.Fatalf("page %d: checksum %08X, written %08X", len(pages), got, want)
		}
		p := oggPage{flags: b[off+5], granule: int64(binary.LittleEndian.Uint64(b[off+6:])),
			seq: binary.LittleEndian.Uint32(b[off+18:]), segs: b[off+27 : off+head], body: b[off+head : off+head+size]}
		if p.seq != uint32(len(pages)) {
			t.Fatalf("page %d has sequence %d", len(pages), p.seq)
		}
		pages = append(pages, p)
		off += head + size
	}
	return pages
}

// packetsOf joins the pages' segments back into packets.
func packetsOf(pages []oggPage) [][]byte {
	var out [][]byte
	var cur []byte
	for _, p := range pages {
		at := 0
		for _, s := range p.segs {
			cur = append(cur, p.body[at:at+int(s)]...)
			at += int(s)
			if s < 255 {
				out = append(out, cur)
				cur = nil
			}
		}
	}
	return out
}

func TestRefusals(t *testing.T) {
	for name, b := range map[string][]byte{
		"empty":    nil,
		"not riff": []byte("RIFX0000WAVEfmt "),
		"pcm":      riff(fmtChunk(1, 0x12), []byte("data\x00\x00\x00\x00")),
		"old":      riff(fmtChunk(0xFFFF, 0x12), chunk("vorb", make([]byte, 0x28)), chunk("data", nil)),
	} {
		if _, err := ToOgg(b); err == nil {
			t.Errorf("%s: converted", name)
		}
	}
}

func riff(parts ...[]byte) []byte {
	body := append([]byte("WAVE"), bytes.Join(parts, nil)...)
	return append(append([]byte("RIFF"), le32(uint32(len(body)))...), body...)
}

func chunk(tag string, body []byte) []byte {
	return append(append([]byte(tag), le32(uint32(len(body)))...), body...)
}

func fmtChunk(codec uint16, size int) []byte {
	b := make([]byte, size)
	binary.LittleEndian.PutUint16(b, codec)
	binary.LittleEndian.PutUint16(b[2:], 2)
	binary.LittleEndian.PutUint32(b[4:], 44100)
	return chunk("fmt ", b)
}

func le32(v uint32) []byte { return binary.LittleEndian.AppendUint32(nil, v) }

// loginMusic is the login music's WEM from the checkout's game files (the test skips without them).
func loginMusic(t *testing.T) []byte {
	t.Helper()
	game := testgame.Find()
	if game == "" {
		t.Skip("no game files (set " + testgame.Env + ")")
	}
	d, err := depot.Open(game)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	b, err := d.Read("Audio_Wwise/943882028.ogg")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestLoginMusic converts build 854's login music. DAWNGATE_WWVORBIS_OUT=<file> also writes the result (to compare
// its decoding with vgmstream-cli's of the WEM).
func TestLoginMusic(t *testing.T) {
	wem := loginMusic(t)
	info, err := Read(wem)
	if err != nil || info.Channels != 2 || info.SampleRate != 44100 || info.Samples != 7272819 {
		t.Fatalf("info %+v, %v", info, err)
	}
	out, err := ToOgg(wem)
	if err != nil {
		t.Fatal(err)
	}
	if f := os.Getenv("DAWNGATE_WWVORBIS_OUT"); f != "" {
		os.MkdirAll(filepath.Dir(f), 0o755)
		if err := os.WriteFile(f, out, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pages := readPages(t, out)
	packets := packetsOf(pages)
	if len(packets) < 3 || string(packets[0][1:7]) != "vorbis" || packets[0][0] != 1 || packets[1][0] != 3 || packets[2][0] != 5 {
		t.Fatal("not the three Vorbis headers first")
	}
	if pages[0].flags != oggFirst || len(pages[0].segs) != 1 {
		t.Fatal("the identification header isn't alone on the first page")
	}
	last := pages[len(pages)-1]
	if last.flags&oggLast == 0 || last.granule != 7272819 {
		t.Fatalf("the last page: flags %d, granule %d", last.flags, last.granule)
	}
	prev := int64(0)
	for i, p := range pages {
		if p.granule != -1 {
			if p.granule < prev {
				t.Fatalf("page %d: granule %d after %d", i, p.granule, prev)
			}
			prev = p.granule
		}
	}
	t.Logf("%d bytes -> %d bytes, %d pages, %d packets", len(wem), len(out), len(pages), len(packets))
}

// TestDamaged: a cut or changed file fails without a panic.
func TestDamaged(t *testing.T) {
	wem := loginMusic(t)
	for _, n := range []int{20, 60, 94, 200, 1800, 2000, 5000, len(wem) / 2} {
		ToOgg(wem[:n]) // an error or a shorter file, never a panic
	}
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 200; i++ {
		b := append([]byte(nil), wem[:4000]...)
		for k := 0; k < 8; k++ {
			b[rng.Intn(len(b))] = byte(rng.Intn(256))
		}
		ToOgg(b)
	}
}
