package exepatch

// Every shaper in the Profile's Career (Options.NoAllShapers leaves it out). The server's stat group ShaperStats has a row
// for each shaper the player has games with, but the client's handler of the answer (StatsManager_OnShaperStatsResult
// 0x00AA5B80) keeps the five most played: it puts each row into a list sorted by games, doesn't add one that would come
// last to a list of five or more (0x00AA5D8E), and drops the last after an insert that made six (0x00AA5DDD). Both
// compares take 127 instead of 5, the most their signed byte holds. The list's copy (0x00AA3BD0) and the profile builder
// (0x004EF6A0) take any length.
//
// EA's chart (ShaperChartView) has five icon boxes and sizes its bars for five rows, so the patch goes only with our list
// that replaces the chart (client_ui/profile/ShaperList.as, in the client's Collection archive).
var allShapersSites = []struct {
	va        uint32
	orig, new []byte
}{
	{0x00AA5D8E, mustHex("83f905736e"), mustHex("83f97f736e")}, // cmp ecx, 5 -> 127; jae: a full list takes no new last
	{0x00AA5DDD, mustHex("83f905761f"), mustHex("83f97f761f")}, // cmp ecx, 5 -> 127; jbe: else the last one goes
}
