// Package wwvorbis turns a Wwise Vorbis WEM (Audiokinetic's Vorbis: codec 0xFFFF in a RIFF file) into a standard Ogg
// Vorbis file, which a browser plays. Nothing is decoded: Wwise keeps the encoder's audio packets and only takes
// things out, which are put back (the method of ww2ogg, hcs64/ww2ogg, written anew here):
//
//   - The three Vorbis headers. The identification header is made from the WEM's fmt and vorb fields, the comment
//     header is a fresh one, and the setup header is rebuilt from Wwise's stripped one: its codebooks are numbers
//     into a shared library (codebooks.go), its floors, residues, mappings and modes lack the fields that have one
//     possible value.
//   - In each audio packet (the "modified packets" of Wwise 2012 and later), the packet type bit and, for a long
//     window, the previous and the next window's size flags, which the decoder needs and Wwise derives from the
//     neighbours.
//   - The Ogg pages with their granule positions (each packet's decoded samples counted from the modes' block
//     sizes, the last page ending at the WEM's sample count).
//
// Only the forms build 854's banks hold are read (a vorb block inside a 0x42-byte fmt chunk, or a vorb chunk of
// 0x2A, 0x32 or 0x34 bytes, little-endian RIFF, external codebooks); the older forms with 8-byte packet headers or
// the three headers kept whole are refused.
package wwvorbis

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// Info is what a WEM says about its audio.
type Info struct {
	Channels   int
	SampleRate int
	Samples    int64 // the decoded length per channel (0: not given)
}

// wem is a parsed WEM.
type wem struct {
	Info
	avgBytes   uint32
	modPackets bool   // the packets lack the type bit and the window flags
	noGranule  bool   // the packet headers are 2 bytes (the size) instead of 6 (size and granule)
	setupOff   uint32 // in the data chunk
	audioOff   uint32
	bs0, bs1   uint8 // the block sizes' powers of two
	data       []byte
}

var errNotWEM = errors.New("wwvorbis: not a Wwise Vorbis WEM")

// Read gives a WEM's audio facts without converting it.
func Read(b []byte) (Info, error) {
	w, err := parse(b)
	if err != nil {
		return Info{}, err
	}
	return w.Info, nil
}

func parse(b []byte) (*wem, error) {
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, errNotWEM
	}
	var fmtChunk, vorb, data []byte
	for off := 12; off+8 <= len(b); {
		tag := string(b[off : off+4])
		n := int64(binary.LittleEndian.Uint32(b[off+4:]))
		body := off + 8
		if int64(body)+n > int64(len(b)) {
			if tag != "data" {
				return nil, fmt.Errorf("wwvorbis: chunk %q past the file's end", tag)
			}
			n = int64(len(b) - body) // a streamed file cut at its end: take what is there
		}
		switch tag {
		case "fmt ":
			fmtChunk = b[body : body+int(n)]
		case "vorb":
			vorb = b[body : body+int(n)]
		case "data":
			data = b[body : body+int(n)]
		}
		off = body + int(n) // Wwise doesn't pad an odd chunk
	}
	if fmtChunk == nil || data == nil || len(fmtChunk) < 0x12 {
		return nil, errNotWEM
	}
	if binary.LittleEndian.Uint16(fmtChunk) != 0xFFFF {
		return nil, fmt.Errorf("wwvorbis: codec 0x%04X, not Vorbis", binary.LittleEndian.Uint16(fmtChunk))
	}
	w := &wem{data: data}
	w.Channels = int(binary.LittleEndian.Uint16(fmtChunk[2:]))
	w.SampleRate = int(binary.LittleEndian.Uint32(fmtChunk[4:]))
	w.avgBytes = binary.LittleEndian.Uint32(fmtChunk[8:])
	if w.Channels < 1 || w.Channels > 255 || w.SampleRate < 1 {
		return nil, fmt.Errorf("wwvorbis: %d channels at %d Hz", w.Channels, w.SampleRate)
	}
	inFmt := vorb == nil
	if inFmt {
		if len(fmtChunk) != 0x42 {
			return nil, fmt.Errorf("wwvorbis: no vorb block (fmt is 0x%X bytes)", len(fmtChunk))
		}
		vorb = fmtChunk[0x18:]
	}
	u32 := func(at int) uint32 { return binary.LittleEndian.Uint32(vorb[at:]) }
	switch {
	case inFmt || len(vorb) == 0x2A:
		if len(vorb) < 0x2A {
			return nil, errNotWEM
		}
		w.noGranule = true
		switch u32(4) { // ww2ogg's reading of this field: these four values mean whole packets
		case 0x4A, 0x4B, 0x69, 0x70:
		default:
			w.modPackets = true
		}
		w.setupOff, w.audioOff = u32(0x10), u32(0x14)
		w.bs0, w.bs1 = vorb[0x28], vorb[0x29]
	case len(vorb) == 0x32 || len(vorb) == 0x34:
		w.setupOff, w.audioOff = u32(0x18), u32(0x1C)
		w.bs0, w.bs1 = vorb[0x30], vorb[0x31]
	default:
		return nil, fmt.Errorf("wwvorbis: a vorb chunk of 0x%X bytes (an older Wwise: not read)", len(vorb))
	}
	w.Samples = int64(u32(0))
	if w.bs0 < 6 || w.bs0 > 13 || w.bs1 < w.bs0 || w.bs1 > 13 {
		return nil, fmt.Errorf("wwvorbis: block sizes 2^%d and 2^%d", w.bs0, w.bs1)
	}
	return w, nil
}

// packet is one packet of the data chunk.
type packet struct {
	payload []byte
	next    uint32 // the next packet's offset in the data chunk
}

func (w *wem) packetAt(off uint32) (packet, error) {
	head := uint32(6)
	if w.noGranule {
		head = 2
	}
	if uint64(off)+uint64(head) > uint64(len(w.data)) {
		return packet{}, fmt.Errorf("wwvorbis: a packet header at %d past the data's end", off)
	}
	size := uint32(binary.LittleEndian.Uint16(w.data[off:]))
	end := uint64(off) + uint64(head) + uint64(size)
	if end > uint64(len(w.data)) {
		return packet{}, fmt.Errorf("wwvorbis: a packet at %d of %d bytes past the data's end", off, size)
	}
	return packet{payload: w.data[off+head : uint32(end)], next: uint32(end)}, nil
}

// vendor is the comment header's vendor string.
const vendor = "OpenDawngate: Wwise Vorbis rebuilt as Ogg Vorbis (ww2ogg's method)"

// serial is the Ogg stream's serial number (one stream per file: any number does).
const serial = 0x44474D55 // "UMGD"

// ToOgg converts a Wwise Vorbis WEM into an Ogg Vorbis file.
func ToOgg(b []byte) ([]byte, error) {
	w, err := parse(b)
	if err != nil {
		return nil, err
	}
	o := newOggWriter(serial)

	// the identification header, alone on the first page
	var id bitWriter
	vorbisHeader(&id, 1)
	id.write(0, 32) // the version
	id.write(uint32(w.Channels), 8)
	id.write(uint32(w.SampleRate), 32)
	id.write(0, 32) // the maximum bit rate
	id.write(w.avgBytes*8, 32)
	id.write(0, 32) // the minimum bit rate
	id.write(uint32(w.bs0), 4)
	id.write(uint32(w.bs1), 4)
	id.write(1, 1) // framing
	o.packet(id.b, 0)
	o.flush(false)

	// the comment header and the setup header on the next; the audio starts on a page of its own
	var com bitWriter
	vorbisHeader(&com, 3)
	com.write(uint32(len(vendor)), 32)
	for i := 0; i < len(vendor); i++ {
		com.write(uint32(vendor[i]), 8)
	}
	com.write(0, 32) // no user comments
	com.write(1, 1)  // framing
	o.packet(com.b, 0)

	setup, err := w.packetAt(w.setupOff)
	if err != nil {
		return nil, err
	}
	if setup.next != w.audioOff {
		return nil, fmt.Errorf("wwvorbis: the first audio packet (%d) doesn't follow the setup header (%d)", w.audioOff, setup.next)
	}
	var sw bitWriter
	vorbisHeader(&sw, 5)
	blockflags, err := rebuildSetup(setup.payload, w.Channels, &sw)
	if err != nil {
		return nil, err
	}
	o.packet(sw.b, 0)
	o.flush(false)

	if err := w.audio(o, blockflags); err != nil {
		return nil, err
	}
	return o.out, nil
}

// vorbisHeader writes a header packet's type and "vorbis".
func vorbisHeader(w *bitWriter, typ uint32) {
	w.write(typ, 8)
	for _, c := range []byte("vorbis") {
		w.write(uint32(c), 8)
	}
}

// audio writes the audio packets, each restored to a whole Vorbis packet, with their granule positions.
func (w *wem) audio(o *oggWriter, blockflags []bool) error {
	modeBits := ilog(uint32(len(blockflags) - 1))
	size := func(long bool) int64 {
		if long {
			return 1 << w.bs1
		}
		return 1 << w.bs0
	}
	// mode is a packet's mode number: the first bits of a modified packet, after the type bit of a whole one
	mode := func(p []byte) (int, error) {
		r := &bitReader{b: p}
		if !w.modPackets {
			if t, err := r.read(1); err != nil || t != 0 {
				return 0, errors.New("wwvorbis: an audio packet of another type")
			}
		}
		m, err := r.read(modeBits)
		if err != nil || int(m) >= len(blockflags) {
			return 0, fmt.Errorf("wwvorbis: an audio packet's mode %d of %d", m, len(blockflags))
		}
		return int(m), nil
	}

	var granule int64
	var prevLong, havePrev bool
	var out bitWriter
	for off := w.audioOff; off < uint32(len(w.data)); {
		p, err := w.packetAt(off)
		if err != nil {
			return err
		}
		off = p.next
		if len(p.payload) == 0 {
			continue // carries nothing
		}
		m, err := mode(p.payload)
		if err != nil {
			return err
		}
		long := blockflags[m]
		packetBytes := p.payload
		if w.modPackets {
			out = bitWriter{b: make([]byte, 0, len(p.payload)+1)}
			out.write(0, 1) // the packet type: audio
			out.write(uint32(m), modeBits)
			if long { // the window's shape: whether the previous and the next block are long
				nextLong := false
				if off < uint32(len(w.data)) {
					if q, err := w.packetAt(off); err == nil && len(q.payload) > 0 {
						if nm, err := mode(q.payload); err == nil {
							nextLong = blockflags[nm]
						}
					}
				}
				out.write(b2u(prevLong), 1)
				out.write(b2u(nextLong), 1)
			}
			r := &bitReader{b: p.payload, pos: modeBits}
			rest, _ := r.read(8 - modeBits) // the first byte's other bits
			out.write(rest, 8-modeBits)
			for _, c := range p.payload[1:] {
				out.write(uint32(c), 8)
			}
			packetBytes = out.b
		}
		// the samples this packet completes: a quarter of each of the two overlapping blocks (none for the first)
		if havePrev {
			granule += size(prevLong)/4 + size(long)/4
		}
		prevLong, havePrev = long, true
		last := off >= uint32(len(w.data))
		g := granule
		if last && w.Samples > 0 && g > w.Samples {
			g = w.Samples // the end cut to the WEM's length
		}
		if len(o.body) >= oggPageBody {
			o.flush(false)
		}
		o.packet(packetBytes, g)
	}
	if !havePrev {
		return errors.New("wwvorbis: no audio packets")
	}
	o.flush(true)
	return nil
}

// pow is b^e, stopping once past 2^32.
func pow(b, e uint32) uint64 {
	v := uint64(1)
	for ; e > 0 && v <= 1<<32; e-- {
		v *= uint64(b)
	}
	return v
}

func b2u(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}

// rebuildSetup reads Wwise's stripped setup header and writes the standard one after its type and "vorbis"; it
// returns each mode's block flag (true: the long block).
func rebuildSetup(p []byte, channels int, w *bitWriter) ([]bool, error) {
	r := &bitReader{b: p}
	fail := func(err error) ([]bool, error) {
		return nil, fmt.Errorf("wwvorbis: the setup header: %w", err)
	}
	var short error
	c := func(n int) uint32 { // a field copied as it is; a short packet's error is returned at the end
		v, err := copyField(r, w, n)
		if err != nil && short == nil {
			short = err
		}
		return v
	}

	books := c(8) + 1
	shapes := make([]bookShape, books)
	for i := range shapes {
		id, err := r.read(10)
		if err != nil {
			return fail(err)
		}
		if shapes[i], err = library().rebuild(int(id), w); err != nil {
			return fail(err)
		}
	}
	w.write(0, 6)  // the time domain transforms: one,
	w.write(0, 16) // of type 0

	floors := c(6) + 1
	for i := uint32(0); i < floors; i++ {
		w.write(1, 16) // floor type 1, the only one Wwise writes
		parts := c(5)
		classes := make([]uint32, parts)
		maxClass := uint32(0)
		for j := range classes {
			classes[j] = c(4)
			if classes[j] > maxClass {
				maxClass = classes[j]
			}
		}
		dims := make([]uint32, maxClass+1)
		for j := range dims {
			dims[j] = c(3) + 1
			sub := c(2)
			if sub != 0 {
				if c(8) >= books {
					return fail(errors.New("a floor's master book past the codebooks"))
				}
			}
			for k := 0; k < 1<<sub; k++ {
				if b := c(8); b != 0 && b-1 >= books {
					return fail(errors.New("a floor's sub-class book past the codebooks"))
				}
			}
		}
		c(2) // the multiplier
		rangeBits := int(c(4))
		for j := range classes {
			for k := uint32(0); k < dims[classes[j]]; k++ {
				c(rangeBits)
			}
		}
	}

	residues := c(6) + 1
	for i := uint32(0); i < residues; i++ {
		typ, err := r.read(2)
		if err != nil {
			return fail(err)
		}
		if typ > 2 {
			return fail(fmt.Errorf("residue type %d", typ))
		}
		w.write(typ, 16)
		c(24) // begin
		c(24) // end
		c(24) // partition size
		classifications := c(6) + 1
		classBook := c(8)
		if classBook >= books {
			return fail(errors.New("a residue's class book past the codebooks"))
		}
		// libvorbis' check of the class book: classifications^dimensions values fit in its entries
		if sh := shapes[classBook]; sh.dims < 1 || pow(classifications, sh.dims) > uint64(sh.entries) {
			return fail(fmt.Errorf("a residue's class book of %d entries in %d dimensions for %d classes",
				sh.entries, sh.dims, classifications))
		}
		cascade := make([]uint32, classifications)
		for j := range cascade {
			low := c(3)
			high := uint32(0)
			if c(1) != 0 {
				high = c(5)
			}
			cascade[j] = high<<3 | low
		}
		for j := range cascade {
			for k := 0; k < 8; k++ {
				if cascade[j]&(1<<k) != 0 && c(8) >= books {
					return fail(errors.New("a residue book past the codebooks"))
				}
			}
		}
	}

	mappings := c(6) + 1
	chanBits := ilog(uint32(channels - 1))
	for i := uint32(0); i < mappings; i++ {
		w.write(0, 16) // mapping type 0, the only one
		submaps := uint32(1)
		if c(1) != 0 {
			submaps = c(4) + 1
		}
		if c(1) != 0 { // square polar coupling
			steps := c(8) + 1
			for j := uint32(0); j < steps; j++ {
				mag, ang := c(chanBits), c(chanBits)
				if mag == ang || int(mag) >= channels || int(ang) >= channels {
					return fail(errors.New("a coupling of nonsense channels"))
				}
			}
		}
		if c(2) != 0 {
			return fail(errors.New("a mapping's reserved field isn't 0"))
		}
		if submaps > 1 {
			for j := 0; j < channels; j++ {
				if c(4) >= submaps {
					return fail(errors.New("a channel's sub-map past the sub-maps"))
				}
			}
		}
		for j := uint32(0); j < submaps; j++ {
			c(8) // the unused time configuration
			if c(8) >= floors {
				return fail(errors.New("a sub-map's floor past the floors"))
			}
			if c(8) >= residues {
				return fail(errors.New("a sub-map's residue past the residues"))
			}
		}
	}

	modes := c(6) + 1
	flags := make([]bool, modes)
	for i := range flags {
		flags[i] = c(1) != 0
		w.write(0, 16) // the window type
		w.write(0, 16) // the transform type
		if c(8) >= mappings {
			return fail(errors.New("a mode's mapping past the mappings"))
		}
	}
	w.write(1, 1) // framing

	if short != nil {
		return fail(short)
	}
	if (r.pos+7)/8 != len(p) {
		return fail(fmt.Errorf("%d bits read from %d bytes", r.pos, len(p)))
	}
	return flags, nil
}
