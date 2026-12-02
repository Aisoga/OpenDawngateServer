package mapc

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"dawngate/server/internal/setup/mapc/bake"
	"dawngate/server/internal/setup/mapmm/ground"
	"dawngate/server/internal/setup/mapmm/los"
	"dawngate/server/internal/setup/mapmm/navgraph"
	"dawngate/server/internal/setup/mapmm/tagmap"
	"dawngate/server/internal/setup/snap"
	"dawngate/server/internal/setup/testgame"
)

// The pins. RingMadeUp* are CM_Ring's files that need no game file, the graphs and the assets from made-up templates
// (so the public tests, on Windows and Linux, pin everything the compiler computes); Ring854SHA256 is the whole
// archive from build 854's files with the shared mesh (the level files and the assets), RingTiled854SHA256 the same
// with the tiled ground and no decals (the archive before the baked ground). Re-pinned when a spirit well's height
// became SpiritWellZ (2026-11-12): only the wells' markers changed; again when the Bindings and Cores got their holes in
// both graphs (StructureRadius, 2026-11-12): only the Player and NPC graphs changed. RingMadeUp hashes the preview's PNGs
// by their pixels since 2026-11-25 (pinDigest), so the pin no longer depends on the Go version's PNG encoder.
const (
	RingMadeUpSHA256   = "01071b65867e6cf7844af272cb5fe70c09f873850fde2c31df104cc55dfa129c"
	Ring854SHA256      = "a5d71fcde84e8d97f6517ea3a4592a6f381eae7a3d54ba504934c325930bce76"
	RingTiled854SHA256 = "77a6eab24f74e39f74fa5e870c9365e8d32729822c61df506a34e3e0cc5819d0"
)

// madeUpTemplate is a made-up graph template: two triangles and made-up header values (navgraph's tests' kind).
func madeUpTemplate(layer uint32) []byte {
	img := navgraph.FromPolygons([]navgraph.Polygon{
		{{0, 0, 0.5}, {4, 0, 0.5}, {0, 3, 0.5}},
		{{4, 0, 0.5}, {4, 3, 0.5}, {0, 3, 0.5}},
	}, nil)
	g := img.Graphs[0]
	g.Layer = layer
	g.BuildScale, g.VoxSize, g.Radius, g.Step, g.Height = 2.0, 0.35, 1.25, 0.45, 4.5
	for i := range g.Constant {
		g.Constant[i] = byte(i*29 + 11 + int(layer))
	}
	return navgraph.Write(img)
}

// madeUpTags is a .tags file with the game's 16 names in reverse order (no hashes).
func madeUpTags() []byte {
	b := make([]byte, 16+64*16)
	copy(b, "sgat")
	binary.LittleEndian.PutUint32(b[8:], 16)
	for i := range 16 {
		copy(b[16+64*i:], tagmap.Names[15-i])
	}
	return b
}

// ringMadeUp are CM_Ring's game-free files, named.
func ringMadeUp(t *testing.T) []snap.File {
	t.Helper()
	r, cm := Check(ring(t), nil)
	if !r.OK {
		t.Fatalf("%+v", r.Findings)
	}
	player, npc, err := navgraph.Build(cm.Layers.Walk(), cm.NavSpec(), madeUpTemplate(1), madeUpTemplate(2))
	if err != nil {
		t.Fatal(err)
	}
	outl, mm, err := cm.FogFiles()
	if err != nil {
		t.Fatal(err)
	}
	timg, err := cm.TagImage(madeUpTags())
	if err != nil {
		t.Fatal(err)
	}
	prev, err := cm.Preview(r)
	if err != nil {
		t.Fatal(err)
	}
	files := []snap.File{{Name: "player", Data: player}, {Name: "npc", Data: npc}, {Name: "outlines", Data: outl},
		{Name: "minimap", Data: mm}, {Name: "los", Data: LoSTGA(cm.Layers.LoS())}, {Name: "grass", Data: cm.Layers.GrassTGA()},
		{Name: "tags", Data: timg}}
	for _, n := range []string{"preview.json", "layout.png", "objects.png", "graph_npc.png", "tags.png", "ground.png"} {
		files = append(files, snap.File{Name: n, Data: prev[n]})
	}
	as, err := cm.Assets(madeUpAssetData(t), madeUpBounds)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range as.Names {
		files = append(files, snap.File{Name: n, Data: as.Files[n]})
	}
	return files
}

// pinDigest is a file's hash for a pin: a PNG's is its pixels' (the size, then each pixel as 8-bit NRGBA), because
// image/png's compressed bytes change with the Go version (Go 1.27's encoder writes other, larger streams than 1.24-1.26
// for the same pixels); every other file's is its bytes'.
func pinDigest(t *testing.T, name string, data []byte) string {
	t.Helper()
	if !strings.HasSuffix(name, ".png") {
		return digest(data)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	r := img.Bounds()
	px := binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(nil, uint32(r.Dx())), uint32(r.Dy()))
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			px = append(px, c.R, c.G, c.B, c.A)
		}
	}
	return digest(px)
}

// TestRingMadeUp pins CM_Ring's game-free files (each one's hash is logged for a diff; a PNG's is its pixels').
func TestRingMadeUp(t *testing.T) {
	files := ringMadeUp(t)
	var all bytes.Buffer
	for _, f := range files {
		d := pinDigest(t, f.Name, f.Data)
		t.Logf("%-34s %8d %s", f.Name, len(f.Data), d[:16])
		all.WriteString(d)
	}
	if got := digest(all.Bytes()); got != RingMadeUpSHA256 {
		t.Errorf("SHA-256 %s, pinned %s", got, RingMadeUpSHA256)
	}
	again := ringMadeUp(t)
	for i := range files {
		if !bytes.Equal(files[i].Data, again[i].Data) {
			t.Errorf("%s differs between two runs", files[i].Name)
		}
	}
	// the graphs: the NPC graph holds the Player graph's squares and the two Guardian islands
	_, cm := Check(ring(t), nil)
	for _, g := range []struct {
		b    []byte
		want int
	}{{files[0].Data, cm.Player.Areas}, {files[1].Data, cm.NPC.Areas}} {
		img, err := navgraph.Parse(g.b)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(img.Graphs[0].Areas); n != g.want {
			t.Errorf("%d areas, %d expected", n, g.want)
		}
	}
}

// TestGame builds CM_Ring from build 854's files with the shared mesh and compares the archive with the pin.
func TestGame(t *testing.T) {
	dir := testgame.Dir(t)
	in, err := ReadInputs(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, r, err := Build(ring(t), in, SharedMesh{}, nil)
	if err != nil {
		t.Fatalf("%v %+v", err, r)
	}
	if got := digest(b); got != Ring854SHA256 {
		t.Errorf("SHA-256 %s, pinned %s", got, Ring854SHA256)
	}
	a, err := snap.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	e := EntriesFor("CM_Ring")
	want := []string{e.Player, e.NPC, e.Mesh, e.Outlines, e.Minimap, e.LoS, e.Grass, e.Tags, e.TagImage, e.Model}
	for _, tj := range []int{0, 1} { // the baked ground's 2 x 2 tiles and its cliff
		for _, ti := range []int{0, 1} {
			want = append(want, BakeTileEntry("CM_Ring", ti, tj))
		}
	}
	want = append(want, CliffEntry("CM_Ring"))
	for _, n := range AssetNames("CM_Ring") {
		want = append(want, AssetEntry(n))
	}
	if len(a.Entries) != len(want) {
		t.Fatalf("%d entries, %d expected", len(a.Entries), len(want))
	}
	read := map[string][]byte{}
	for i, en := range a.Entries {
		if en.Name != want[i] {
			t.Errorf("entry %d: %s, %s expected", i, en.Name, want[i])
		}
		if read[en.Name], err = a.Read(en); err != nil {
			t.Fatal(err)
		}
	}
	// the line-of-sight map is laid out as the shipped ones (the header but for the size)
	images := testgame.Read(t, "images.snap")
	sm, err := los.FromArchive(images, "images/8bit/SM_Map_v5_LineOfSight.tga")
	if err != nil {
		t.Fatal(err)
	}
	ours := read[e.LoS]
	if !bytes.Equal(ours[:12], sm[:12]) || !bytes.Equal(ours[16:18], sm[16:18]) || len(ours) != len(sm) {
		t.Errorf("our line-of-sight header % x, the shipped % x (%d and %d bytes)", ours[:18], sm[:18], len(ours),
			len(sm))
	}
	if info, err := bake.CheckModel(read[e.Model]); err != nil || info.Materials != 5 {
		t.Errorf("the ground model: %+v %v", info, err)
	} else {
		t.Logf("ground model %+v", info)
	}
	// the tiled style is as before the bake came: CM_Ring's archive with its old ground
	tiled := ring(t)
	tiled.Ground = Ground{Style: "tiled"}
	b, r, err = Build(tiled, in, SharedMesh{}, nil)
	if err != nil {
		t.Fatalf("%v %+v", err, r)
	}
	if got := digest(b); got != RingTiled854SHA256 {
		t.Errorf("tiled: SHA-256 %s, pinned %s", got, RingTiled854SHA256)
	}
	if info, err := ground.CheckModel(read[e.Model]); err == nil {
		t.Errorf("the baked model passes the tiled check: %+v", info)
	}
}
