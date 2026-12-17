package exepatch

// The front end's window fits the primary monitor's work area (Options.NoFrontFit leaves it out; patch_client.py's
// FIT_*, front_fit_code() has the assembly). The display-mode chooser 0x0096B080 sizes the windowed front end from the
// preferences' WindowSizeWidth/Height when both are stored, else from 3/4 of the monitor's width at 16:9, and never
// looks at the monitor's height: on a wide monitor (2560 x 1080, 3440 x 1440) the window is taller than the screen.
// Both the stored and the computed size leave the chooser through 0x0096B32F (the match's path joins later); the site's
// three loads (esi = the width's out-pointer, eax = w, ecx = h) become a call of .dgx's frontfit piece, which returns
// them with the size fitted: when the client size, centred in the work area (SystemParametersInfoA(SPI_GETWORKAREA)) as
// the canvas centres it, with the frame of the framed front end's style (AdjustWindowRectEx(WS_CAPTION | WS_SYSMENU |
// WS_THICKFRAME | WS_MINIMIZEBOX, no menu, WS_EX_WINDOWEDGE | WS_EX_CLIENTEDGE), the style the game gives it at the
// start) would leave the work area, the size becomes the largest exact 16:9 (16k x 9k) that fits. A size that fits
// stays exactly as it is; a failed call keeps the size; the preferences are never written.
const (
	fitSite = 0x0096B32F // the chooser's common exit (front end only)
)

var fitOrig = mustHex("8b742448" + "8b442410" + "8b4c2414") // mov esi,[esp+0x48]; mov eax,[esp+0x10]; mov ecx,[esp+0x14]

// frontFitCode is the frontfit piece (203 bytes, for dgxPieceAt("frontfit")'s VA; patch_client.py's front_fit_code()
// assembles the same bytes from its source).
func frontFitCode() []byte {
	return mustHex("6083ec208b7424548b7c245833c089042489442404894424088944240c680003000050680000ce008d44240c50ff153cc8" +
		"1a0185c0747c6a008d442414506a006a30ff15a4c81a0185c074678b0424f7d88b4c24083bc17d028bc103c08b4c2418" +
		"2b4c24102bc88b442404f7d88b54240c3bc27d028bc203c08b54241c2b5424142bd03bf17f043bfa7e2885c97e2485d2" +
		"7e20c1e9048bc233d2bb09000000f7f33bc176028bc185c074088d3cc0c1e0048bf08974243c897c24388b84248c0000" +
		"008944242483c42061c3")
}

// frontFitSite is the chooser's exit: a call of the piece and seven nops.
func frontFitSite() dragGrabSite {
	va, _, _ := dgxPieceAt("frontfit")
	return dragGrabSite{fitSite, fitOrig, append(append([]byte{0xE8}, rel32At(fitSite+5, va)...), bytes90(7)...)}
}
