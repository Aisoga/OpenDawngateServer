package wwvorbis

import "encoding/binary"

// The Ogg container (RFC 3533): pages of at most 255 segments, a packet laced as 255-byte segments and one shorter
// segment, each page with the granule position of the last packet that ends on it (-1 when none does) and a CRC.

// oggCRC is the page checksum's table: CRC-32 with the polynomial 0x04C11DB7, most significant bit first, start 0,
// no final XOR.
var oggCRC = func() (t [256]uint32) {
	for i := range t {
		c := uint32(i) << 24
		for k := 0; k < 8; k++ {
			if c&0x80000000 != 0 {
				c = c<<1 ^ 0x04C11DB7
			} else {
				c <<= 1
			}
		}
		t[i] = c
	}
	return
}()

func oggChecksum(b []byte) uint32 {
	var c uint32
	for _, x := range b {
		c = c<<8 ^ oggCRC[byte(c>>24)^x]
	}
	return c
}

const (
	oggContinued = 0x01
	oggFirst     = 0x02
	oggLast      = 0x04
	// oggPageBody is the size at which a page of audio packets is closed (a usual encoder's choice).
	oggPageBody = 4096
)

// oggWriter lays packets into the pages of one logical stream.
type oggWriter struct {
	out     []byte
	serial  uint32
	seq     uint32
	segs    []byte
	body    []byte
	granule int64 // of the last packet that ended on the page being filled (-1: none yet)
	cont    bool  // the page being filled starts with the rest of a packet
	started bool  // a page has been written (the next one isn't the stream's first)
}

func newOggWriter(serial uint32) *oggWriter { return &oggWriter{serial: serial, granule: -1} }

// packet adds a packet that ends at granule, opening new pages when one is full.
func (o *oggWriter) packet(p []byte, granule int64) {
	for i := 0; ; i++ {
		if len(o.segs) == 255 { // full: the packet starts or goes on in the next page
			o.flush(false)
			o.cont = i > 0
		}
		n := len(p) - i*255
		if n >= 255 {
			o.segs = append(o.segs, 255)
			o.body = append(o.body, p[i*255:i*255+255]...)
			continue
		}
		o.segs = append(o.segs, byte(n)) // the shorter last segment (0 when the length is a multiple of 255)
		o.body = append(o.body, p[i*255:]...)
		break
	}
	o.granule = granule
}

// flush writes the page being filled (none when it is empty and not the stream's last).
func (o *oggWriter) flush(last bool) {
	if len(o.segs) == 0 && !last {
		return
	}
	var flags byte
	if o.cont {
		flags |= oggContinued
	}
	if !o.started {
		flags |= oggFirst
	}
	if last {
		flags |= oggLast
	}
	h := make([]byte, 27, 27+len(o.segs))
	copy(h, "OggS")
	h[5] = flags
	binary.LittleEndian.PutUint64(h[6:], uint64(o.granule))
	binary.LittleEndian.PutUint32(h[14:], o.serial)
	binary.LittleEndian.PutUint32(h[18:], o.seq)
	h[26] = byte(len(o.segs))
	h = append(h, o.segs...)
	start := len(o.out)
	o.out = append(append(o.out, h...), o.body...)
	binary.LittleEndian.PutUint32(o.out[start+22:], oggChecksum(o.out[start:]))
	o.seq++
	o.started = true
	o.segs, o.body, o.granule, o.cont = o.segs[:0], o.body[:0], -1, false
}
