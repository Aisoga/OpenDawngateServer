package wwvorbis

import "errors"

// Vorbis packs its fields least significant bit first: a field's bit 0 is the lowest unused bit of the current byte.
// The reader and the writer below follow that order, which the WEM's packets use as well.

var errShort = errors.New("wwvorbis: a packet ends inside a field")

// bitReader reads fields from b.
type bitReader struct {
	b   []byte
	pos int // in bits
}

// read is the next n bits (0 to 32) as a number.
func (r *bitReader) read(n int) (uint32, error) {
	if n < 0 || n > 32 || r.pos+n > len(r.b)*8 {
		return 0, errShort
	}
	var v uint32
	for got := 0; got < n; {
		off := r.pos & 7
		take := 8 - off
		if take > n-got {
			take = n - got
		}
		v |= uint32(r.b[r.pos>>3]>>off) & (1<<take - 1) << got
		got += take
		r.pos += take
	}
	return v, nil
}

// bitWriter builds a packet field by field.
type bitWriter struct {
	b []byte
	n int // in bits
}

// write appends v's low n bits (0 to 32).
func (w *bitWriter) write(v uint32, n int) {
	for n > 0 {
		off := w.n & 7
		if off == 0 {
			w.b = append(w.b, 0)
		}
		take := 8 - off
		if take > n {
			take = n
		}
		w.b[len(w.b)-1] |= byte(v&(1<<take-1)) << off
		v >>= take
		n -= take
		w.n += take
	}
}

// copyField reads n bits from r and writes them to w: the most common step of the setup header's rebuild.
func copyField(r *bitReader, w *bitWriter, n int) (uint32, error) {
	v, err := r.read(n)
	if err != nil {
		return 0, err
	}
	w.write(v, n)
	return v, nil
}

// ilog is Vorbis' ilog: the number of bits v needs (0 for 0).
func ilog(v uint32) int {
	n := 0
	for v != 0 {
		n++
		v >>= 1
	}
	return n
}
