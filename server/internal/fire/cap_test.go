package fire

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"testing/iotest"

	"dawngate/server/internal/logging"
)

// A header over MaxPayload is refused as soon as it is in: the reader doesn't wait for (or buffer) the payload it
// claims, and a frame at the cap still passes.
func TestReaderPayloadCap(t *testing.T) {
	at, _ := Encode(Frame{Component: 9, Command: 2, Payload: make([]byte, 100)})
	over, _ := Encode(Frame{Component: 9, Command: 2, ID: 1, Payload: make([]byte, 101)})
	// the stream ends after the second header: a reader that waited for its payload would see EOF instead
	r := NewReader(iotest.OneByteReader(bytes.NewReader(append(at, over[:HeaderLen]...))))
	r.MaxPayload = 100
	if f, err := r.Next(); err != nil || len(f.Payload) != 100 {
		t.Fatalf("frame at the cap: %v, %d bytes", err, len(f.Payload))
	}
	_, err := r.Next()
	if !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("frame over the cap: %v", err)
	}
	if want := "fire: frame over the payload cap: 101 bytes claimed, 100 allowed (component 0x0009, command 0x0002)"; err.Error() != want {
		t.Fatalf("error %q, want %q", err, want)
	}
	var b strings.Builder
	LogEnd(logging.New(&b), "blaze", r, err)
	if got := b.String(); !strings.Contains(got, "connection closed: fire: frame over the payload cap") ||
		strings.Contains(got, "unparsed") {
		t.Fatalf("LogEnd: %s", got)
	}
	// without a cap the wire's own limit holds: the largest frame passes
	big, _ := Encode(Frame{Payload: make([]byte, MaxPayload)})
	if f, err := NewReader(bytes.NewReader(big)).Next(); err != nil || len(f.Payload) != MaxPayload {
		t.Fatalf("largest frame: %v, %d bytes", err, len(f.Payload))
	}
}

// A payload over 65,535 bytes goes as a jumbo frame (the flag in the header's byte 9, the length's upper half behind
// the header); a plain frame's bytes are as before, and nothing over the client's cap is written or read.
func TestJumboFrames(t *testing.T) {
	for _, n := range []int{0, 1, 0xFFFF, 0x10000, 0x10001, 0x54321, MaxJumboPayload} {
		payload := bytes.Repeat([]byte{0xA5}, n)
		want := Frame{Component: 0x081F, Command: 0x76, Type: Reply, ID: 0xABCDE, Payload: payload}
		b, err := Encode(want)
		if err != nil {
			t.Fatalf("%d bytes: %v", n, err)
		}
		head, flag := HeaderLen, byte(0)
		if n > 0xFFFF {
			head, flag = HeaderLen+JumboLen, 0x10
		}
		if len(b) != head+n || b[9]&0xF0 != flag || int(b[0])<<8|int(b[1]) != n&0xFFFF ||
			(n > 0xFFFF && int(b[12])<<8|int(b[13]) != n>>16) {
			t.Fatalf("%d bytes: %d bytes on the wire, header % x", n, len(b), b[:head])
		}
		b = append(b, 1, 2, 3) // the start of the next frame
		f, err := NewReader(iotest.HalfReader(bytes.NewReader(b))).Next()
		if err != nil || f.ID != want.ID || f.Type != Reply || !bytes.Equal(f.Payload, payload) {
			t.Fatalf("%d bytes: Next %v, id %#x, %d bytes", n, err, f.ID, len(f.Payload))
		}
		raw, f, err := ReadFrame(iotest.HalfReader(bytes.NewReader(b)))
		if err != nil || !bytes.Equal(raw, b[:len(b)-3]) || f.ID != want.ID || !bytes.Equal(f.Payload, payload) ||
			!bytes.Equal(Payload(raw), payload) {
			t.Fatalf("%d bytes: ReadFrame %v, %d raw bytes, %d bytes", n, err, len(raw), len(f.Payload))
		}
		for _, m := range []int{5, 0x12345} { // another payload, over and under the plain length
			out, err := WithPayload(raw, make([]byte, m))
			if err != nil {
				t.Fatal(err)
			}
			if _, f, err := ReadFrame(bytes.NewReader(out)); err != nil || len(f.Payload) != m || f.ID != want.ID || f.Command != 0x76 {
				t.Fatalf("%d -> %d bytes: %v, %d bytes, id %#x", n, m, err, len(f.Payload), f.ID)
			}
		}
	}
	over := []byte{0, 1, 0, 9, 0, 2, 0, 0, 0x10, 0x10, 0, 0, 0, 8} // claims 0x80001 bytes
	if _, _, err := ReadFrame(bytes.NewReader(over)); !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("ReadFrame over the cap: %v", err)
	}
	if _, err := NewReader(bytes.NewReader(over)).Next(); !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("Next over the cap: %v", err)
	}
	r := NewReader(bytes.NewReader(over))
	r.MaxPayload = MaxPayload // a server's connection takes no jumbo frame
	if _, err := r.Next(); !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("Next over a server's cap: %v", err)
	}
	if _, _, err := ReadFrame(bytes.NewReader(over[:13])); err == nil {
		t.Fatal("a cut jumbo header passed")
	}
}
