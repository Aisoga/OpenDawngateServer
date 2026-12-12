package exepatch

// The match's window on the monitor the game's window is on (Options.NoMonitor leaves it out; patch_client.py's MON_*,
// monitor_code() has the assembly). As shipped every way out of the windowed front end lands on the primary monitor: a
// Borderless Window is moved to (0, 0) (EACanvas' fullscreen setter 0x007657A0: SetWindowPos(HWND_TOP, 0, 0, w, h))
// with the size of D3D adapter 0's monitor (the render manager's slot +0x2C, 0x00996300), exclusive Fullscreen resets
// the device made on adapter 0, and the way back centres the window in the primary's work area (EACanvas 0x00765640,
// SystemParametersInfoA(SPI_GETWORKAREA)). Five sites call .dgx's monitor piece:
//   - size (0x00996300, the slot's first bytes jump there): the size of the monitor the window is on
//     (MonitorFromWindow, MONITOR_DEFAULTTOPRIMARY), its rectangle kept in .tls's slack (monitorState);
//   - place (0x007658C8, the setter's call [SetWindowPos]): for HWND_TOP (Borderless) with that size, x and y become
//     the kept rectangle's top left while MonitorFromPoint still finds a monitor there; HWND_TOPMOST (exclusive) as
//     shipped;
//   - work (0x007656CF, the centred placement's call [SystemParametersInfoA]): the work area of the window's monitor
//     when the window fits in it;
//   - full and borderless (0x0096B0D5, 0x0096B0ED, the display-mode chooser's calls of the two options): Fullscreen
//     answers no while the window is on another monitor than the device's adapter's (GetAdapterMonitor), and the
//     Borderless Window getter then answers yes, so Fullscreen there is a borderless window on that monitor.
//
// Every failure falls back to the shipped call. A window that lies on no monitor (the test lanes park theirs off the
// desktop) counts as the primary's, as shipped.
const (
	monSizeSite         = 0x00996300 // the render manager's slot +0x2C (thiscall (adapter, &w, &h), ret 0xC)
	monPlaceSite        = 0x007658C8 // EACanvas' fullscreen setter: call [SetWindowPos]
	monWorkSite         = 0x007656CF // EACanvas' centred placement: call [SystemParametersInfoA]
	monFullSite         = 0x0096B0D5 // the display-mode chooser: call 0x0096A360 (the Fullscreen option)
	monBorderlessSite   = 0x0096B0ED // the display-mode chooser: call 0x0096A2E0 (the Borderless Window option)
	monitorState        = 0x01C000F0 // .tls slack: RECT, the monitor the last size answer came from
	monitorFlag         = 0x01C00100 // .tls slack: byte, 1 = this mode change's Fullscreen made borderless
	monitorEntrySize    = 0x000      // the piece's entries, by offset
	monitorEntryPlace   = 0x085
	monitorEntryWork    = 0x0DE
	monitorEntryFull    = 0x15D
	monitorEntryBorders = 0x1B4
)

var (
	monSizeOrig       = mustHex("8b44240c" + "8b4c2408") // mov eax,[esp+0xc]; mov ecx,[esp+8]
	monPlaceOrig      = mustHex("ff1598c71a01")          // call [SetWindowPos]
	monWorkOrig       = mustHex("ff15a4c81a01")          // call [SystemParametersInfoA]
	monFullOrig       = mustHex("e886f2ffff")            // call 0x0096A360
	monBorderlessOrig = mustHex("e8eef1ffff")            // call 0x0096A2E0
)

// monitorCode is the monitor piece (448 bytes, for dgxPieceAt("monitor")'s VA; patch_client.py's monitor_code()
// assembles the same bytes from its source).
func monitorCode() []byte {
	return mustHex("a1a8bcbc0185c074626a0150ff1548c81a0185c0745583ec28c70424280000005450ff15c0c71a0185c0743c8b442404" +
		"a3f000c0018b4c240c890df800c0012bc88b442408a3f400c0018b5424108915fc00c0012bd083c4288b44240889088b" +
		"44240c8910c20c0083c4288b44240c8b4c24088b542404505152e86115d1fe83c40cc20c00837c240800754ca1f800c0" +
		"012b05f000c0013b442414753ba1fc00c0012b05f400c0013b442418752a6a00ff35f400c001ff35f000c001ff15bcc7" +
		"1a0185c07412a1f000c0018944240ca1f400c00189442410ff2598c71a01837c24043075728b868c00000085c074686a" +
		"0150ff1548c81a0185c0745b83ec28c70424280000005450ff15c0c71a0185c074428b44241c2b4424143bc77c368b44" +
		"24202b4424183bc37c2a8b5424348b44241489028b4424188942048b44241c8942088b44242089420c83c428b8010000" +
		"00c2100083c428ff25a4c81a01c6050001c00100e8a755cefe84c07446538b1da8bcbc0185db74376a0153ff1548c81a" +
		"018bd885db7428a1e0e0bc0185c0741fff35f000bd01508b00ff503c85c0740f3bc3740bc6050001c001015b32c0c35b" +
		"b001c3c3e8d754cefe0a050001c001c3")
}

// monitorSites are the five sites in patch_client.py's MON_ENTRIES order.
func monitorSites() []dragGrabSite {
	va, _, _ := dgxPieceAt("monitor")
	call := func(at, entry uint32, pad int) []byte {
		b := append([]byte{0xE8}, rel32At(at+5, va+entry)...)
		return append(b, bytes90(pad)...)
	}
	jmp := append([]byte{0xE9}, rel32At(monSizeSite+5, va+monitorEntrySize)...)
	return []dragGrabSite{
		{monSizeSite, monSizeOrig, append(jmp, bytes90(3)...)},
		{monPlaceSite, monPlaceOrig, call(monPlaceSite, monitorEntryPlace, 1)},
		{monWorkSite, monWorkOrig, call(monWorkSite, monitorEntryWork, 1)},
		{monFullSite, monFullOrig, call(monFullSite, monitorEntryFull, 0)},
		{monBorderlessSite, monBorderlessOrig, call(monBorderlessSite, monitorEntryBorders, 0)},
	}
}

func bytes90(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = 0x90
	}
	return b
}
