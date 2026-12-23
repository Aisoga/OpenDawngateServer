// Package fire implements Blaze's "Fire" framing (as in Darkspore's BlazeSDK; docs/BLAZE.md):
//
//	u16 payload length, u16 component, u16 command, u16 error, u32 (message type << 28 | message id)
//
// followed by a TDF payload of that length. Message types: 0 request, 1 reply, 2 notification,
// 3 error reply. Requests start at message id 0; a reply carries its request's id.
//
// A payload over 65,535 bytes goes as a jumbo frame: bit 20 of the u32 (JumboFlag) is set and a second u16, the
// length's upper half, follows the header. The client reads one of up to 512 KiB (its frame reader 0x00C72320: the
// flag, the two bytes, and its cap, which the connection's setup 0x00C75AF0 never makes less than 0x80000).
package fire

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sort"

	"dawngate/server/internal/logging"
	"dawngate/server/internal/tdf"
)

// MsgType is a frame's message type.
type MsgType uint8

// Message types.
const (
	Request      MsgType = 0
	Reply        MsgType = 1
	Notification MsgType = 2
	ErrorReply   MsgType = 3
)

var msgTypeNames = [...]string{"request", "reply", "notification", "error-reply"}

func (t MsgType) String() string {
	if int(t) < len(msgTypeNames) {
		return msgTypeNames[t]
	}
	return fmt.Sprint(uint8(t))
}

// HeaderLen is the size of a frame header, without a jumbo frame's two bytes more (JumboLen).
const HeaderLen = 12

// A jumbo frame: its flag in the header's u32, the size of the length's upper half behind the header, and the largest
// payload the client takes (its incoming cap).
const (
	JumboFlag       = 1 << 20
	JumboLen        = 2
	MaxJumboPayload = 0x80000
)

// headerSize is the size of the header that starts with the HeaderLen bytes b.
func headerSize(b []byte) int {
	if binary.BigEndian.Uint32(b[8:])&JumboFlag != 0 {
		return HeaderLen + JumboLen
	}
	return HeaderLen
}

// payloadSize is the payload's size by the whole header b (headerSize bytes).
func payloadSize(b []byte) int {
	n := int(binary.BigEndian.Uint16(b[0:]))
	if headerSize(b) > HeaderLen {
		n |= int(binary.BigEndian.Uint16(b[HeaderLen:])) << 16
	}
	return n
}

// Frame is one Fire message.
type Frame struct {
	Component uint16
	Command   uint16
	Error     uint16
	Type      MsgType
	ID        uint32 // 20 bits on the wire
	Payload   []byte
}

// Encode returns the frame's wire bytes: a jumbo frame for a payload over 65,535 bytes, an error for one over
// MaxJumboPayload (the client would drop the connection).
func Encode(f Frame) ([]byte, error) {
	b := make([]byte, HeaderLen)
	binary.BigEndian.PutUint16(b[2:], f.Component)
	binary.BigEndian.PutUint16(b[4:], f.Command)
	binary.BigEndian.PutUint16(b[6:], f.Error)
	binary.BigEndian.PutUint32(b[8:], uint32(f.Type)<<28|f.ID&0xFFFFF)
	return WithPayload(b, f.Payload)
}

// WithPayload is the frame that starts with the header raw (more may follow it) with another payload: the length and
// the jumbo flag set for it, the header's other bits as they were.
func WithPayload(raw, payload []byte) ([]byte, error) {
	n := len(payload)
	if n > MaxJumboPayload {
		return nil, fmt.Errorf("fire: payload of %d bytes is over the client's cap of %d", n, MaxJumboPayload)
	}
	b := append(make([]byte, 0, HeaderLen+JumboLen+n), raw[:HeaderLen]...)
	binary.BigEndian.PutUint16(b[0:], uint16(n))
	word := binary.BigEndian.Uint32(b[8:]) &^ uint32(JumboFlag)
	if n > 0xFFFF {
		word |= JumboFlag
		b = binary.BigEndian.AppendUint16(b, uint16(n>>16))
	}
	binary.BigEndian.PutUint32(b[8:], word)
	return append(b, payload...), nil
}

// Payload is the payload of a whole frame's bytes, nil for less than its header.
func Payload(raw []byte) []byte {
	if len(raw) < HeaderLen || len(raw) < headerSize(raw) {
		return nil
	}
	return raw[headerSize(raw):]
}

// ReadFrame reads one frame from r: its bytes as sent and the frame. A header that claims more than MaxJumboPayload
// bytes is ErrFrameTooLarge, before its payload is read.
func ReadFrame(r io.Reader) ([]byte, Frame, error) {
	raw := make([]byte, HeaderLen, HeaderLen+JumboLen)
	if _, err := io.ReadFull(r, raw); err != nil {
		return nil, Frame{}, err
	}
	if n := headerSize(raw); n > HeaderLen {
		raw = raw[:n]
		if _, err := io.ReadFull(r, raw[HeaderLen:]); err != nil {
			return nil, Frame{}, err
		}
	}
	head, n := len(raw), payloadSize(raw)
	if n > MaxJumboPayload {
		return nil, Frame{}, tooLarge(raw, n, MaxJumboPayload)
	}
	raw = append(raw, make([]byte, n)...)
	if _, err := io.ReadFull(r, raw[head:]); err != nil {
		return nil, Frame{}, err
	}
	return raw, frameOf(raw, head, n), nil
}

// frameOf is the frame of b, whose header has head bytes and whose payload has n.
func frameOf(b []byte, head, n int) Frame {
	msg := binary.BigEndian.Uint32(b[8:])
	return Frame{
		Component: binary.BigEndian.Uint16(b[2:]),
		Command:   binary.BigEndian.Uint16(b[4:]),
		Error:     binary.BigEndian.Uint16(b[6:]),
		Type:      MsgType(msg >> 28),
		ID:        msg & 0xFFFFF,
		Payload:   append([]byte(nil), b[head:head+n]...),
	}
}

func tooLarge(b []byte, n, max int) error {
	return fmt.Errorf("%w: %d bytes claimed, %d allowed (component %#04x, command %#04x)", ErrFrameTooLarge,
		n, max, binary.BigEndian.Uint16(b[2:]), binary.BigEndian.Uint16(b[4:]))
}

// The payload caps of a server's connection (Reader.MaxPayload). Before login a client sends only small requests:
// the redirector's getServerInstance (200 bytes in the client's capture), preAuth (231), ping and login (50 in the
// capture; about 420 with the longest name and password tried, 289 and 100 characters). PreLoginMaxPayload leaves
// about ten times that. After login the cap is a plain frame's own (the u16 length): the client's largest request seen
// is startMatchmaking (745 bytes), but what chat, petitions or settings may carry isn't bounded by the client.
const (
	PreLoginMaxPayload = 4096
	MaxPayload         = 0xFFFF
)

// ErrFrameTooLarge is Next's error for a frame whose header claims more than Reader.MaxPayload bytes; the
// payload isn't read, and the stream can't be resynchronised, so the connection is closed.
var ErrFrameTooLarge = errors.New("fire: frame over the payload cap")

// Reader splits a byte stream into frames.
type Reader struct {
	// MaxPayload is the largest payload Next accepts (0 = MaxJumboPayload). It is checked as soon as a header is in,
	// before the payload is buffered.
	MaxPayload int

	src   io.Reader
	buf   []byte
	chunk []byte
}

// NewReader reads frames from src.
func NewReader(src io.Reader) *Reader { return &Reader{src: src, chunk: make([]byte, 65536)} }

// Next returns the next complete frame. At the end of the stream it returns io.EOF (or the read
// error); Pending then holds any bytes that didn't form a whole frame. A header over MaxPayload ends the stream
// with an error wrapping ErrFrameTooLarge.
func (r *Reader) Next() (Frame, error) {
	for {
		if len(r.buf) >= HeaderLen {
			if head := headerSize(r.buf); len(r.buf) >= head {
				max := r.MaxPayload
				if max <= 0 {
					max = MaxJumboPayload
				}
				n := payloadSize(r.buf)
				if n > max {
					return Frame{}, tooLarge(r.buf, n, max)
				}
				if len(r.buf) >= head+n {
					f := frameOf(r.buf, head, n)
					r.buf = r.buf[head+n:]
					return f, nil
				}
			}
		}
		n, err := r.src.Read(r.chunk)
		r.buf = append(r.buf, r.chunk[:n]...)
		if err != nil && n == 0 {
			return Frame{}, err
		}
	}
}

// Pending returns the bytes read but not yet returned as a frame.
func (r *Reader) Pending() []byte { return r.buf }

// Components names the Blaze component ids for the log; preAuth announces them (CIDS). These are the
// 19 components compiled into the client (B4, docs/data/blaze_components.txt): each component's
// constructor stores its id at +8 next to its vtable, whose slot 1 returns "<Name>Component". The first
// 13 are standard BlazeSDK 3.x components; 0x081F to 0x0827 are Dawngate's own, registered from
// snlobby_platform_blaze.cpp. BGAMetagame is not a component: its classes belong to
// BattlegroundsAccounts (getBasicData 0x73, getCompleteData 0x76).
var Components = map[uint16]string{
	1: "Authentication", 4: "GameManager", 5: "Redirector", 6: "Playgroups", 7: "Stats",
	9: "Util", 10: "CensusData", 15: "Messaging", 21: "Rooms", 25: "AssociationLists",
	27: "GpsContentController", 28: "GameReporting", 0x7802: "UserSessions",
	0x081F: "BattlegroundsAccounts", 0x0820: "BGEcommerce", 0x0823: "BGOps", 0x0825: "Entry",
	0x0826: "LivingLore", 0x0827: "BGWeb",
}

// ComponentName returns a component's name, or "component<id>".
func ComponentName(id uint16) string {
	if n, ok := Components[id]; ok {
		return n
	}
	return fmt.Sprintf("component%d", id)
}

// ComponentIDs returns the known component ids in ascending order.
func ComponentIDs() []uint16 {
	ids := make([]uint16, 0, len(Components))
	for id := range Components {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// Describe logs an incoming frame: a header line and its decoded TDF (or a hexdump if it doesn't
// decode). the password members (SecretLabels) are written as *** (an empty one stays empty), and a
// payload that doesn't decode but holds such a member's tag isn't dumped, so no log holds a password.
func Describe(log *logging.Log, who string, f Frame) {
	log.Logf(who, "<- %s(0x%04x) cmd 0x%04x %s id %d err %#x, %d bytes",
		ComponentName(f.Component), f.Component, f.Command, f.Type, f.ID, f.Error, len(f.Payload))
	s, err := tdf.Decode(f.Payload)
	if err != nil {
		log.Log(who, fmt.Sprintf("   (TDF decode failed: %v)\n", err)+SafeHexdump(f.Payload))
		return
	}
	MaskSecrets(s)
	log.Log(who, "   TDF:\n"+tdf.Pretty(s, 2))
}

// SecretLabels are the TDF members that hold a password (docs/data/tdf_member_tables.txt): LoginRequest,
// CreateAccountParameters, ExpressLoginRequest and CreatePersonaRequest's PASS, UpdateAccountRequest's CPWD, the
// Rooms' PSWD, and LoginRequest's TOKN (empty from the game; the launcher's kept login, a password equivalent, since
// LAUNCH5). Logs never show their values.
var SecretLabels = []string{"PASS", "CPWD", "PSWD", "TOKN"}

// Masked is what a non-empty secret member is logged as.
const Masked = "***"

func isSecret(label string) bool {
	for _, l := range SecretLabels {
		if label == l {
			return true
		}
	}
	return false
}

// MaskSecrets replaces the value of every non-empty secret member (SecretLabels) in s, at any depth, with Masked; an
// empty one stays empty (so the log still shows the client's empty retry after a refused login).
func MaskSecrets(s *tdf.Struct) {
	for i := range s.Fields {
		f := &s.Fields[i]
		if isSecret(f.Label) {
			switch v := f.Value.(type) {
			case string:
				if v != "" {
					f.Value = Masked
				}
			case []byte:
				if len(v) > 0 {
					f.Value = Masked
				}
			default:
				f.Value = Masked
			}
			continue
		}
		maskValue(f.Value)
	}
}

func maskValue(v tdf.Value) {
	switch x := v.(type) {
	case *tdf.Struct:
		MaskSecrets(x)
	case *tdf.List:
		for _, it := range x.Items {
			maskValue(it)
		}
	case *tdf.Map:
		for _, e := range x.Entries {
			maskValue(e.Value)
		}
	case *tdf.Union:
		if x.Field != nil { // a union member is a field of its own: mask it as a struct of one
			one := tdf.Struct{Fields: []tdf.Field{*x.Field}}
			MaskSecrets(&one)
			*x.Field = one.Fields[0]
		}
	case *tdf.ListUnion:
		if x.Value != nil {
			MaskSecrets(x.Value)
		}
	}
}

// SafeHexdump is logging.Hexdump of bytes that may hold a request, unless they contain the wire tag of a secret
// member (SecretLabels): then only a note, since the bytes could hold a password.
func SafeHexdump(b []byte) string {
	for _, l := range SecretLabels {
		tag := tdf.EncodeLabel(l)
		if bytes.Contains(b, tag[:]) {
			return fmt.Sprintf("    (%d bytes not dumped: they hold the tag %s, which may carry a password)", len(b), l)
		}
	}
	return logging.Hexdump(b)
}

// LogEnd logs the end of a connection: leftover bytes and a read error other than EOF, if any.
func LogEnd(log *logging.Log, who string, r *Reader, err error) {
	if errors.Is(err, ErrFrameTooLarge) { // the pending bytes are the refused frame's start: not dumped
		log.Logf(who, "connection closed: %v (%d bytes unread)", err, len(r.Pending()))
		return
	}
	if p := r.Pending(); len(p) > 0 {
		log.Logf(who, "connection closed with %d unparsed bytes:\n%s", len(p), SafeHexdump(p))
	}
	if err != nil && !errors.Is(err, io.EOF) {
		log.Logf(who, "read error: %s: %v", logging.ErrName(err), err)
	}
}
