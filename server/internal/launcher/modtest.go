package launcher

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/modedit"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/modc"
)

// The editors' Test (MODED6; the map editor's with MAPLAUNCH1, maptest.go): the launcher's own Play for This PC with one
// mod or on one map. What differs from a Play is one value that This PC holds while the test runs (thisPC.SetTest): the
// host copy, the server's arguments and the player copy (launcherPlayGame's prepare) read the mod from it instead of the
// mods folder, or the map every game is played on. It lives in memory only, so after a Start-Client that was killed
// nothing of it is left but a folder, which the next start removes (removeTestFolders), and what it built into the two
// copies, whose next setup installs the player's own again.
//
// The test's folder (<Dawngate-Data>\mod-editor\test, the map editor's \editor\test) holds the mod (check\<id>) and the
// server's copy of the data folder (data\), so nothing the test's games leave reaches the player's accounts.

// launcherTest is what a Test needs beside Play's work (launcherGame).
type launcherTest struct {
	data       string // Start-Client's data folder: the tests' folders are in it (testDir)
	mapsDir    string // the maps folder: a mod may name one of its maps
	copy       string // the player copy
	pc         testServer
	endSession func(tag string) bool
}

// testDir is an editor's Tests' folder in the data folder, beside the editor's other files there.
func testDir(data, editor string) string {
	if editor == mapEditorID {
		return filepath.Join(data, "editor", "test") // where its cache\ and out\ are since its first release
	}
	return filepath.Join(data, editor, "test")
}

// editorTest is one Test. Its fields are under launcherApp.mu once it runs.
type editorTest struct {
	editor    string // whose: modEditorID or mapEditorID
	id, title string // the mod's id, or the map's name
	what      string // "your mod", "your map"
	level     string // the map every game of it is played on
	pkg       string // a map's package
	dir       string // its folder
	// make writes the mod's folder of mods below dir (nil, a map's test: the player's own mods are played)
	make func(dir string) (mods string, err error)

	status          testStatus
	stop            bool // the player stopped it
	began, stepFrom time.Time
	lines           []string      // Play's last lines, once it is over
	over            chan struct{} // closed when everything is put back

	// Test again (a map's): next is the Test for which this one's game is closed; waiting: this one waits for the last
	// one's end
	next    *editorTest
	waiting bool
}

// testStatus is how far a Test is, for both editors' pages.
type testStatus struct {
	step             string // modedit.Step...
	running, stopped bool
	err              string
	started          time.Time
}

// newTest is a Test of an editor's that starts now.
func (lt *launcherTest) newTest(editor, id, title, what, level string) *editorTest {
	now := time.Now()
	return &editorTest{editor: editor, id: id, title: title, what: what, level: level, dir: testDir(lt.data, editor), began: now, stepFrom: now,
		over: make(chan struct{}), status: testStatus{step: modedit.StepBuilding, running: true, started: now}}
}

// The Test's sentences.
const (
	errTestData = "Your results and loadouts on This PC couldn't be copied for the test: the disk may be full, or another program has them open."
	errTestGone = "This PC is this folder's Start-Server now, which can't play the test. Close it, then press Test again."
	textEnding  = "The last test is still ending. Try again in a moment."
	textRunning = "A test is running already. Stop it first, or quit its game."
	textClosing = "Closing the game for the new test" // Test again
)

// testQuitWait is how long a Quit waits for a Test to put everything back.
var testQuitWait = 5 * time.Second

var errNoTest = errors.New("No test is running.")

// stepText names a step on the page and in a failure.
func (t *editorTest) stepText(step string) string {
	switch step {
	case modedit.StepBuilding:
		return "Building " + t.what
	case modedit.StepPreparing:
		return "Preparing the game"
	case modedit.StepStarting:
		return "Starting the game"
	case modedit.StepRunning:
		return "The game is running. This closes when you quit it."
	case modedit.StepEnding:
		return "Ending the test"
	}
	return ""
}

// modGame is the launcher as the mod editor's Game.
type modGame struct{ a *launcherApp }

func (g modGame) Refusal() string { return g.a.testRefusal() }

func (g modGame) Start(req modedit.TestRequest) error { return g.a.startModTest(req) }

func (g modGame) Status() *modedit.TestStatus {
	v := g.a.testView(modEditorID)
	if v == nil {
		return nil
	}
	return &modedit.TestStatus{ID: v.id, Title: v.title, Step: v.step, Text: v.text, Note: v.note, Pct: v.pct,
		Running: v.running, Stopped: v.stopped, Error: v.err, Started: v.started}
}

func (g modGame) Stop() error { return g.a.stopTest(modEditorID, false) }

// testView is an editor's last Test as its page shows it.
type testView struct {
	testStatus
	id, title, pkg string
	text, note     string
	pct            int
	lines          []string
}

// testView is nil while the editor had no Test in this run. The other editor's Tests aren't its own.
func (a *launcherApp) testView(editor string) *testView {
	a.mu.Lock()
	defer a.mu.Unlock()
	t := a.tests[editor]
	if t == nil {
		return nil
	}
	v := &testView{testStatus: t.status, id: t.id, title: t.title, pkg: t.pkg}
	if !v.running {
		v.lines = t.lines
		return v
	}
	v.text, v.pct = t.stepText(v.step), -1
	if t.waiting {
		v.text = textClosing
		return v
	}
	v.lines = append([]string(nil), a.lines...)
	switch v.step {
	case modedit.StepBuilding: // the match host's first setup has a measure
		if s, pct := a.game.test.pc.status(); s == thisPCSetup && pct > 0 {
			v.pct, v.note = pct, "The first time takes longer: the match host is set up (about half a minute, 1.5 GB)."
		}
	case modedit.StepPreparing:
		if a.stepItems > 0 {
			v.pct = min(a.stepItems*100/max(a.stepItemsOf, playSetupItems), 99)
		}
	case modedit.StepRunning:
		v.pct = 100
	}
	return v
}

// stopTest ends an editor's running Test: its game is closed (force: at once), or its steps start none.
func (a *launcherApp) stopTest(editor string, force bool) error {
	a.mu.Lock()
	t := a.tests[editor]
	if t == nil || !t.status.running {
		a.mu.Unlock()
		return errNoTest
	}
	t.stop, t.status.stopped = true, true
	game := a.g    // the test's own: no other runs beside it
	if t.waiting { // or the last test's, which is being closed already
		game = nil
	}
	if game != nil {
		a.closeAsked = true
	} else if t.status.step != modedit.StepEnding {
		t.status.step = modedit.StepEnding
	}
	a.mu.Unlock()
	a.logf("test %s: stopped by the player", t.id)
	if game != nil {
		go a.game.closeGame(game, force)
	}
	return nil
}

// testRefusal is why no Test can start now ("": one can).
func (a *launcherApp) testRefusal() string {
	lt := a.game.test
	if lt == nil {
		return "Test needs the server on this PC, which this start of the launcher doesn't have."
	}
	a.mu.Lock()
	state, busy, t := a.state, a.busy, a.test
	testing := t != nil && !t.isOver()
	ending := testing && !t.waiting && (t.status.step == modedit.StepEnding || t.status.step == modedit.StepRunning && a.g == nil)
	a.mu.Unlock()
	switch {
	case state == launcherQuitting:
		return "The launcher is quitting."
	case ending:
		return textEnding
	case testing:
		return textRunning
	case state == launcherInGame:
		return "A game is running. Quit it, then press Test again."
	case state != launcherMain:
		return "The launcher is starting a game. Quit that game, then press Test again."
	case busy:
		return "The launcher is changing its server list. Try again in a moment."
	case !fileExists(filepath.Join(lt.copy, "game", "Dawngate.exe")):
		return "The game isn't set up yet. Start it once from the launcher, then press Test again."
	}
	if held, ok := lt.pc.folderServer(); ok {
		return fmt.Sprintf("This folder's %s is running (pid %d), so This PC is that server, and a test can't change it. "+
			"Close it, then press Test again.", held.Program, held.Pid)
	}
	if a.game.otherGame != nil && a.game.otherGame() {
		return "A game from an earlier start still runs on this PC. Close it, then press Test again."
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.logins != nil && a.accounts[ThisPCTag] == nil && a.restored(ThisPCTag) == nil {
		return "Log in to This PC in the launcher first, then press Test."
	}
	return ""
}

func (a *launcherApp) testStep(t *editorTest) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return t.status.step
}

func (t *editorTest) isOver() bool {
	select {
	case <-t.over:
		return true
	default:
		return false
	}
}

// startModTest starts a Test of a mod. An error is a refusal: nothing was changed.
func (a *launcherApp) startModTest(req modedit.TestRequest) error {
	if why := a.testRefusal(); why != "" {
		return errors.New(why)
	}
	level, err := testLevel(a.game.test.mapsDir, req.Mod)
	if err != nil {
		return err
	}
	t := a.game.test.newTest(modEditorID, req.ID, req.Title, "your mod", level)
	t.make = req.Make
	return a.play(t)
}

// testLevel is the map a Test is played on: The Dawngate when the mod may be played there with its rules, else the
// first of Anshavar Pass and the maps folder's.
func testLevel(mapsDir string, m *modc.Mod) (string, error) {
	level := func(name string) *mapc.Map { return &mapc.Map{Name: name, Tuning: name} }
	type candidate struct {
		tag string
		m   *mapc.Map
	}
	all := []candidate{{modc.ShippedTags[blaze.HostedLevel], level(blaze.HostedLevel)}, {"mm", level("MM_Map_v3")}}
	folder, _ := mapc.ReadFolder(mapsDir)
	for _, p := range folder {
		all = append(all, candidate{p.Label.Tag, p.Map})
	}
	names := func(c candidate) bool {
		if m.Maps == nil || m.Maps.Mode != modc.MapsList {
			return m.Maps == nil || m.Maps.Mode == modc.MapsAll
		}
		for _, n := range m.Maps.List {
			if strings.EqualFold(n, c.tag) || strings.EqualFold(n, c.m.Name) {
				return true
			}
		}
		return false
	}
	named := false
	for _, c := range all {
		if !names(c) {
			continue
		}
		named = true
		_, fs := modc.MergeFor(c.m, m)
		ok := true
		for _, f := range fs {
			ok = ok && f.Severity != mapc.Error
		}
		if ok {
			return c.m.Name, nil
		}
	}
	switch {
	case named:
		return "", errors.New("This mod's match rules don't work on any map it names, so it can't be tested. Look at its match rules.")
	case len(m.Bundled.Maps) > 0:
		return "", errors.New("This mod can only be played on its own maps, and Test can't start those. Play it in a custom game instead.")
	}
	return "", errors.New("None of the maps this mod names is on this PC, so it can't be tested. Look at where it's played.")
}

// testStepTo begins a Test's next step; false: it was stopped, or the launcher quits.
func (a *launcherApp) testStepTo(t *editorTest, step string) bool {
	now := time.Now()
	a.mu.Lock()
	ended := t.stop || a.state == launcherQuitting
	was := t.status.step
	took := now.Sub(t.stepFrom)
	if step == modedit.StepEnding || !ended {
		t.status.step, t.stepFrom = step, now
	}
	a.mu.Unlock()
	if ended && step != modedit.StepEnding {
		return false
	}
	a.logf("test %s: %s (the step before, %s, took %s; %s since the click)", t.id, step, was, took.Round(time.Millisecond),
		now.Sub(t.began).Round(time.Millisecond))
	return true
}

func (a *launcherApp) testStopped(t *editorTest) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return t.stop || a.state == launcherQuitting
}

// testServerUp is This PC's server coming up with the Test's mod.
type testServerUp struct{ done chan error }

// buildTest is a Test's first step: the mod's folder, This PC's server stopped and started again with it, until the host
// copy holds it. The server goes on starting while the game copy is set up (up).
func (a *launcherApp) buildTest(t *editorTest) (up *testServerUp, err error) {
	lt := a.game.test
	a.logf("test %s (%s) on %s: building", t.id, t.title, t.level)
	if err := os.RemoveAll(t.dir); err != nil {
		return nil, fmt.Errorf("The folder of the last test can't be emptied: %v. Close the program that has it open.", err)
	}
	mods := ""
	if t.make != nil {
		if mods, err = t.make(t.dir); err != nil {
			a.logf("test %s: its folder: %v", t.id, err)
			return nil, errors.New("The mod couldn't be copied for the test. Look at the free space on the disk.")
		}
	}
	if a.testStopped(t) {
		return nil, errPlayCancelled
	}
	if lt.endSession(ThisPCTag) {
		a.logf("test %s: the session to This PC closed", t.id)
	}
	if err := lt.pc.stopServer("a test of " + extensionByID(t.editor).name()); err != nil {
		return nil, err
	}
	player, password := "", ""
	a.mu.Lock()
	if l := a.accounts[ThisPCTag]; l != nil {
		player, password = l.name, l.password
	}
	a.mu.Unlock()
	st := &serverTest{id: t.id, title: t.title, mods: mods, level: t.level, data: filepath.Join(t.dir, "data"), player: player, password: password,
		stopped: func() bool { return a.testStopped(t) }}
	lt.pc.SetTest(st)
	up = &testServerUp{done: make(chan error, 1)}
	go func() {
		_, err := lt.pc.ensureTest(st, 10*time.Minute) // the first setup of the host copy on a slow disk
		up.done <- err
	}()
	for {
		select {
		case err := <-up.done:
			up.done <- err
			return up, a.testServerErr(err)
		case <-time.After(20 * time.Millisecond):
		}
		if a.testStopped(t) {
			return up, errPlayCancelled
		}
		if st, _ := lt.pc.status(); st == thisPCStarting {
			return up, nil
		}
	}
}

// wait waits until the Test's server answers.
func (up *testServerUp) wait(a *launcherApp, t *editorTest) error {
	for {
		select {
		case err := <-up.done:
			return a.testServerErr(err)
		case <-time.After(20 * time.Millisecond):
		}
		if a.testStopped(t) {
			return errPlayCancelled
		}
	}
}

// testServerErr is why This PC's server doesn't play the Test (nil: it does).
func (a *launcherApp) testServerErr(err error) error {
	lt := a.game.test
	if _, held := lt.pc.folderServer(); held {
		return errors.New(errTestGone)
	}
	if err == nil {
		return nil
	}
	if why := lt.pc.whyFailed(); why != "" {
		return errors.New(capText(pageFailText(why), 400))
	}
	return errors.New(capText(cleanLine(err.Error()), 400))
}

// testBuilt says what a setup made of the Test's mod or map in a copy (where: "client" or "host", as the setup's lines
// name it): its version there, or why it isn't in it, for the player.
func (p *thisPC) testBuilt(t *serverTest, s *setup.Setup, where, copy string) (version, why string) {
	if t.isMap() {
		version, why = mapBuilt(s, where, copy, t.level)
		if why != "" {
			p.say("the test's map isn't in %s: %s", copyName(where), why)
			why = mapLeftText(why)
		}
		if where == "host" { // which holds every map of the folder
			p.sayLeftMaps(s, t.level)
		}
		return version, why
	}
	if v := installedModVersions(copy)[t.id]; v != "" {
		return v, ""
	}
	return "", p.testLeft(t, copyName(where), s.LeftMods(copy))
}

func copyName(where string) string {
	if where == "host" {
		return "the match host"
	}
	return "the game copy"
}

// testLeft is why a setup left the Test's mod out of a copy, for the player; the setup's own words go to the log.
func (p *thisPC) testLeft(t *serverTest, where string, left []modc.Left) string {
	for _, l := range left {
		p.say("the test's mod isn't in %s: %s", where, cleanLine(l.Why))
	}
	return testLeftText(left, t.mods)
}

func testLeftText(left []modc.Left, mods string) string {
	for _, l := range left {
		if text, ok := ownCheckText(l.Why, filepath.Join(mods, l.ID)); ok {
			return text
		}
		if setupWhyOf(l.Why) == setupWhySkin {
			return "The mod clashes with one of your custom skins. Take that skin out of the skins folder for the test."
		}
		return capText(cleanLine(l.Why), 300)
	}
	return "The mod wasn't built into the game."
}

// applyTest gives Play's setup of the player copy a Test's mod in place of the player's own, and its map (a map's test:
// beside the player's own mods and maps).
func applyTest(cs *ContentSetup, t *serverTest) {
	if !t.isMap() {
		cs.ModsDir, cs.ModSet = t.mods, &setup.ModSelection{IDs: []string{t.id}}
	}
	if strings.EqualFold(t.level, blaze.HostedLevel) || strings.EqualFold(t.level, "MM_Map_v3") || cs.MapSet == nil {
		return
	}
	for _, n := range cs.MapSet.Names {
		if strings.EqualFold(n, t.level) {
			return
		}
	}
	cs.MapSet.Names = append(cs.MapSet.Names, t.level)
}

// checkTest says whether the player copy holds the Test's mod or map as the host copy does.
func (p *thisPC) checkTest(t *serverTest, copy string, s *setup.Setup) error {
	have, why := p.testBuilt(t, s, "client", copy)
	if why != "" {
		return errors.New(why)
	}
	p.mu.Lock()
	want := t.version
	p.mu.Unlock()
	kind := "mod"
	if t.isMap() {
		kind = "map"
	}
	if have != want {
		p.say("the test's %s %s: the game copy has version %s, the match host %s", kind, t.id, have, want)
		if t.isMap() {
			return errors.New("The map was saved again while the test got ready, so press Test again.")
		}
		return errors.New("The game and the match host built the mod differently")
	}
	p.say("the test's %s %s is in both copies (version %s)", kind, t.id, have)
	return nil
}

// endTest puts everything back: This PC plays the player's own mods again from its next start on, the test's server
// ends, and its folder goes. The copies get the player's own mods at the next Play, which sets them up each time.
func (a *launcherApp) endTest(t *editorTest, why error) {
	lt := a.game.test
	a.testStepTo(t, modedit.StepEnding)
	a.mu.Lock()
	if why != nil {
		t.status.err = why.Error()
	}
	if a.state != launcherQuitting {
		text := t.stepText(modedit.StepEnding)
		if t.next != nil { // one run for the player: the next one follows
			text = textClosing
		}
		a.state, a.message, a.step = launcherPreparing, text, text
		a.stepItems = 0
	}
	a.mu.Unlock()
	lt.pc.SetTest(nil)
	lt.endSession(ThisPCTag)
	if err := lt.pc.stopServer("the end of the test"); err != nil {
		a.failed(err)
		a.mu.Lock()
		if t.status.err == "" {
			t.status.err = err.Error()
		}
		a.mu.Unlock()
	}
	if err := os.RemoveAll(t.dir); err != nil {
		a.logf("test %s: its folder stays until the next start: %v", t.id, err)
	}
	now := time.Now()
	a.mu.Lock()
	text := a.testDone(t)
	a.mu.Unlock()
	a.logf("test %s: over after %s, everything put back in %s%s", t.id, now.Sub(t.began).Round(time.Millisecond),
		now.Sub(t.stepFrom).Round(time.Millisecond), map[bool]string{true: "", false: ": " + text}[text == ""])
}

// testDone marks a Test over; it gives why it failed ("": it didn't). The caller holds a.mu.
func (a *launcherApp) testDone(t *editorTest) string {
	t.status.step, t.status.running, t.waiting = modedit.StepDone, false, false
	t.lines = append([]string(nil), a.lines...)
	close(t.over)
	return t.status.err
}

// testFailure is the sentence for a step that failed: the step, why, and what to do.
func (t *editorTest) testFailure(step string, err error) error {
	why := strings.TrimSpace(strings.TrimPrefix(err.Error(), "The game copy isn't ready: "))
	if why != "" {
		why = strings.ToUpper(why[:1]) + why[1:]
	}
	if why != "" && !strings.ContainsAny(why[len(why)-1:], ".!?") {
		why += "."
	}
	if !strings.Contains(why, "press Test again") {
		why += " Then press Test again."
	}
	return fmt.Errorf("%s didn't work. %s", t.stepText(step), why)
}

// removeTestFolders removes what a Start-Client that was killed during a Test left. The caller is the only Start-Client
// on this folder.
func removeTestFolders(data string, logf func(string, ...any)) {
	for _, k := range knownExtensions {
		dir := testDir(data, k.id)
		if !fileExists(dir) {
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			logf("the folder of a test that was cut off stays: %v", err)
			continue
		}
		logf("a test of %s was cut off: its folder is removed, and the next Play sets your own mods and maps up again", k.name())
	}
}
