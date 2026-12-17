package discordevents

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The texts' limits in characters (Discord's own: a name has 1-100, a description 1-1000, a location 1-100).
const (
	maxName  = 100
	maxText  = 1000
	maxPlace = 100
)

// tokenRe matches Discord's message-formatting tokens (Reference: Message Formatting), which Discord's own apps draw
// as a name, a picture or a local time and which a website would show as raw text:
//
//	<@ID> <@!ID>   a member        → "@member"  (no name is looked up: no user name leaves the server)
//	<@&ID>         a role          → "@role"
//	<@$ID>         a game profile  → removed
//	<#ID>          a channel       → "#channel"
//	<:NAME:ID> <a:NAME:ID>   a custom emoji → ":NAME:"
//	<t:UNIX> <t:UNIX:STYLE>  a time → "2026-12-24 18:00 UTC" (d, D: the date; t, T: the time; else both)
//	</NAME:ID>     a command       → "/NAME"
//	<id:customize> … a server page → its name in Discord's menu
var tokenRe = regexp.MustCompile(`<(?:@[!&$]?\d{1,20}|#\d{1,20}|a?:[A-Za-z0-9_~]{1,32}:\d{1,20}|t:-?\d{1,12}(?::[tTdDfFsSR])?|/[^<>:\n]{1,100}:\d{1,20}|id:[a-z-]{1,20}(?::\d{1,20})?)>`)

var guildPages = map[string]string{"customize": "Channels & Roles", "browse": "Browse Channels", "guide": "Server Guide",
	"linked-roles": "Linked Roles"}

// readable turns one token into plain text.
func readable(tok string) string {
	in := tok[1 : len(tok)-1]
	switch {
	case strings.HasPrefix(in, "@&"):
		return "@role"
	case strings.HasPrefix(in, "@$"):
		return ""
	case strings.HasPrefix(in, "@"):
		return "@member"
	case strings.HasPrefix(in, "#"):
		return "#channel"
	case strings.HasPrefix(in, "t:"):
		parts := strings.Split(in, ":")
		sec, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			return ""
		}
		t := time.Unix(sec, 0).UTC()
		if t.Year() < 1970 || t.Year() > 9999 {
			return ""
		}
		style := "f"
		if len(parts) == 3 {
			style = parts[2]
		}
		switch style {
		case "d", "D":
			return t.Format("2006-01-02")
		case "t", "T":
			return t.Format("15:04 UTC")
		}
		return t.Format("2006-01-02 15:04 UTC")
	case strings.HasPrefix(in, "/"):
		return in[:strings.LastIndexByte(in, ':')]
	case strings.HasPrefix(in, "id:"):
		return guildPages[strings.Split(in, ":")[1]]
	case strings.HasPrefix(in, "a:"):
		in = in[1:]
		fallthrough
	default: // :NAME:ID
		return in[:strings.LastIndexByte(in, ':')+1]
	}
}

// dropped reports the characters a text loses: control characters (line breaks are handled before), the invisible
// marks that hide or reorder text (zero-width space, word joiner, byte-order mark, the bidirectional overrides and
// isolates, the soft hyphen: Unicode's format characters). The zero-width joiner and non-joiner stay (emoji sequences
// and some scripts need them).
func dropped(r rune) bool {
	switch {
	case r == '\u200c' || r == '\u200d':
		return false
	case unicode.IsControl(r), r == utf8.RuneError:
		return true
	case unicode.Is(unicode.Cf, r):
		return true
	case r == '\u2028' || r == '\u2029':
		return true
	}
	return false
}

// CleanText makes a description plain text: Discord's tokens readable (tokenRe), line breaks as "\n" (at most one
// empty line in a row, no blanks at a line's end), tabs as blanks, every control and invisible character gone, cut
// to 1000 characters ("…"). Markdown (**bold**, [a](link)) stays as typed: the text is plain text, and a site shows
// it as text, never as HTML.
func CleanText(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n", "\t", " ").Replace(s)
	s = tokenRe.ReplaceAllStringFunc(s, readable)
	var lines []string
	empty := 0
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimRightFunc(strings.Map(func(r rune) rune {
			if dropped(r) {
				return -1
			}
			return r
		}, line), unicode.IsSpace)
		if line == "" {
			if empty++; empty > 1 || len(lines) == 0 {
				continue
			}
		} else {
			empty = 0
		}
		lines = append(lines, line)
	}
	return cut(strings.TrimSpace(strings.Join(lines, "\n")), maxText)
}

// CleanLine makes a name or a place one line of plain text: as CleanText, with every line break and run of blanks
// one blank, cut to n characters.
func CleanLine(s string, n int) string {
	s = strings.ToValidUTF8(s, "")
	s = tokenRe.ReplaceAllStringFunc(s, readable)
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case dropped(r):
			return -1
		}
		return r
	}, s)
	return cut(strings.Join(strings.Fields(s), " "), n)
}

// cut shortens s to n characters, the last one "…" when something was cut.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimRightFunc(string(r[:n-1]), unicode.IsSpace) + "…"
}
