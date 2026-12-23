package wwvorbis

import (
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
)

// The codebook library. A Wwise Vorbis setup header names each codebook by a 10-bit number into a library the
// encoder shared with its decoder; the standard header needs the books themselves. Build 854's banks (version 56)
// use the library ww2ogg ships as packed_codebooks.bin (hcs64/ww2ogg; Xiph.org's Vorbis books as Wwise packed them,
// Xiph.org Foundation and Adam Gashlin, BSD 3-Clause: COPYING_ww2ogg.txt beside this file), embedded here unchanged
// (74,164 bytes, SHA-256 442e9442aad0bbd263df4d721d6747a74d440c899978b1fab984bcbf455fd592). Later Wwise versions use
// ww2ogg's other library, packed_codebooks_aoTuV_603.bin, which isn't embedded: with it libvorbis refuses the login
// music's rebuilt setup header and ffmpeg's own decoder makes noise of it (measured against vgmstream's decoding).
// The checks here and in rebuildSetup (whole Huffman trees, the residues' class books) are libvorbis' own and refuse
// a damaged header, but they don't tell the two sets apart: the login music passes them with either. Only a decoding
// does, which is how this library was chosen.
//
// The file is the books back to back, then a table of little-endian 32-bit offsets, one per book and one for the
// table's own start, which is also the file's last four bytes. Each book is packed tighter than in a Vorbis header:
// 4 bits of dimensions instead of 16, 14 bits of entries instead of 24, codeword lengths in 1 to 5 bits instead of
// 5, a lookup type in 1 bit instead of 4, and no sync pattern.

//go:embed packed_codebooks.bin
var standardBooks []byte

// errWrongBooks: a book's codeword lengths don't make a whole tree (libvorbis refuses such a book).
var errWrongBooks = errors.New("its codeword lengths aren't a whole Huffman tree")

type codebookLibrary struct {
	data []byte
	offs []uint32
}

// library is the embedded library, read at its first use.
var library = sync.OnceValue(func() *codebookLibrary {
	l, err := loadLibrary(standardBooks)
	if err != nil {
		panic(err) // the embedded file is fixed: a test reads every book
	}
	return l
})

func loadLibrary(b []byte) (*codebookLibrary, error) {
	if len(b) < 8 {
		return nil, errors.New("wwvorbis: codebook library too short")
	}
	table := binary.LittleEndian.Uint32(b[len(b)-4:])
	if int64(table) > int64(len(b)-4) || (len(b)-int(table))%4 != 0 {
		return nil, errors.New("wwvorbis: codebook library's table outside the file")
	}
	n := (len(b) - int(table)) / 4
	l := &codebookLibrary{data: b[:table], offs: make([]uint32, n)}
	for i := range l.offs {
		l.offs[i] = binary.LittleEndian.Uint32(b[int(table)+4*i:])
		if l.offs[i] > table || (i > 0 && l.offs[i] < l.offs[i-1]) {
			return nil, fmt.Errorf("wwvorbis: codebook library's offset %d out of order", i)
		}
	}
	return l, nil
}

// count is the number of books.
func (l *codebookLibrary) count() int { return len(l.offs) - 1 }

// bookShape is what the setup header's checks need of a book.
type bookShape struct{ dims, entries uint32 }

// rebuild writes book id as a Vorbis setup header codebook.
func (l *codebookLibrary) rebuild(id int, w *bitWriter) (bookShape, error) {
	if id < 0 || id >= l.count() {
		return bookShape{}, fmt.Errorf("wwvorbis: codebook %d isn't in the library (%d books)", id, l.count())
	}
	cb := l.data[l.offs[id]:l.offs[id+1]]
	r := &bitReader{b: cb}
	shape, err := rebuildBook(r, w)
	if err != nil {
		return bookShape{}, fmt.Errorf("wwvorbis: codebook %d: %w", id, err)
	}
	// every byte used: the last one holds the last bits (and one extra zero byte follows when they fill it)
	if len(cb) != 0 && r.pos/8+1 != len(cb) {
		return bookShape{}, fmt.Errorf("wwvorbis: codebook %d: %d bytes, %d bits read", id, len(cb), r.pos)
	}
	return shape, nil
}

func rebuildBook(r *bitReader, w *bitWriter) (bookShape, error) {
	dims, err := r.read(4)
	if err != nil {
		return bookShape{}, err
	}
	entries, err := r.read(14)
	if err != nil {
		return bookShape{}, err
	}
	w.write(0x564342, 24) // "BCV"
	w.write(dims, 16)
	w.write(entries, 24)
	// the codeword lengths must make a whole Huffman tree, as libvorbis demands: their Kraft sum (2^-length each,
	// counted in units of 2^-32) is exactly 1, unless one entry is used
	var kraft uint64
	used := uint32(0)
	add := func(length, n uint32) error {
		if length < 1 || length > 32 {
			return fmt.Errorf("a codeword of %d bits", length)
		}
		kraft += uint64(n) << (32 - length)
		used += n
		return nil
	}
	ordered, err := copyField(r, w, 1)
	if err != nil {
		return bookShape{}, err
	}
	if ordered != 0 {
		first, err := copyField(r, w, 5) // the first length, less one
		if err != nil {
			return bookShape{}, err
		}
		length := first + 1
		for cur := uint32(0); cur < entries; length++ {
			n, err := copyField(r, w, ilog(entries-cur))
			if err != nil {
				return bookShape{}, err
			}
			cur += n
			if cur > entries {
				return bookShape{}, errors.New("ordered lengths past the entries")
			}
			if n > 0 {
				if err := add(length, n); err != nil {
					return bookShape{}, err
				}
			}
		}
	} else {
		lenBits, err := r.read(3)
		if err != nil {
			return bookShape{}, err
		}
		sparse, err := r.read(1)
		if err != nil {
			return bookShape{}, err
		}
		if lenBits == 0 || lenBits > 5 {
			return bookShape{}, errors.New("a codeword length of nonsense size")
		}
		w.write(sparse, 1)
		for i := uint32(0); i < entries; i++ {
			if sparse != 0 {
				present, err := copyField(r, w, 1)
				if err != nil {
					return bookShape{}, err
				}
				if present == 0 {
					continue
				}
			}
			length, err := r.read(int(lenBits))
			if err != nil {
				return bookShape{}, err
			}
			w.write(length, 5)
			if err := add(length+1, 1); err != nil {
				return bookShape{}, err
			}
		}
	}
	if used > 1 && kraft != 1<<32 {
		return bookShape{}, errWrongBooks
	}
	lookup, err := r.read(1)
	if err != nil {
		return bookShape{}, err
	}
	w.write(lookup, 4)
	if lookup == 1 {
		if _, err := copyField(r, w, 32); err != nil { // the minimum
			return bookShape{}, err
		}
		if _, err := copyField(r, w, 32); err != nil { // the delta
			return bookShape{}, err
		}
		valueBits, err := copyField(r, w, 4)
		if err != nil {
			return bookShape{}, err
		}
		if _, err := copyField(r, w, 1); err != nil { // the sequence flag
			return bookShape{}, err
		}
		q, err := quantvals(entries, dims)
		if err != nil {
			return bookShape{}, err
		}
		for i := uint32(0); i < q; i++ {
			if _, err := copyField(r, w, int(valueBits)+1); err != nil {
				return bookShape{}, err
			}
		}
	}
	return bookShape{dims, entries}, nil
}

// quantvals is libvorbis' _book_maptype1_quantvals: the largest v with v^dims <= entries.
func quantvals(entries, dims uint32) (uint32, error) {
	if dims == 0 || entries == 0 {
		return 0, errors.New("a lookup table without entries or dimensions")
	}
	bits := uint32(ilog(entries))
	vals := entries >> ((bits - 1) * (dims - 1) / dims)
	for guard := 0; guard < 1<<16; guard++ {
		acc, acc1 := uint64(1), uint64(1)
		for i := uint32(0); i < dims; i++ {
			acc *= uint64(vals)
			acc1 *= uint64(vals) + 1
			if acc > 1<<40 { // already past every entry count (14 bits): no overflow in the next steps
				break
			}
		}
		switch {
		case acc <= uint64(entries) && acc1 > uint64(entries):
			return vals, nil
		case acc > uint64(entries):
			vals--
		default:
			vals++
		}
	}
	return 0, errors.New("no lookup size fits")
}
