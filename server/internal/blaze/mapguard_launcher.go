package blaze

import "fmt"

// The map check's messages to a player whose Start-Client chose this server's maps and skins in its launcher before
// the game started (the session hello's flagContentChosen): a map of the server's maps folder that the copy lacks, or
// holds in another version, is off for this server in the launcher (or its download failed), and Play there brings
// it. So the message names the launcher's switch and Play, not the maps folder, and is short enough for the
// notification's box (fitsNoticeBox, LOGINNOTE's rule): each text has shorter forms, used when a long game or map name
// doesn't fit (or holds a character the chat reads as markup). A refusal without the launcher keeps its text
// (mapRefusedText, mapFallbackText, mapQueueText). [Our wording, not seen live yet: LAUNCH2b's live test shows it.]

// contentChosen says whether c's Start-Client said in its session hello that the player chose the content in its
// launcher (tunnel.Addr.ContentChosen; false for a direct client and an earlier hello).
func contentChosen(c *Conn) bool { return c.TunnelAddr().ContentChosen() }

// launcherFix ends every launcher message: what the player does.
const launcherFix = "Close the game, switch the map on in the launcher and press Play."

// launcherRefusedText is a refused join's message (what: the game's quoted name or "this game").
func launcherRefusedText(level, what string) string {
	shown := LevelDisplay(level)
	return fitNotice(
		fmt.Sprintf("You can't join %s: your game lacks its map %s. %s", what, shown, launcherFix),
		fmt.Sprintf("You can't join this game: your game lacks its map %s. %s", shown, launcherFix),
		"You can't join this game: your game lacks its map. "+launcherFix)
}

// launcherFallbackText is the message for a game the player creates that plays on SM_Map_v5 instead of level.
func launcherFallbackText(level string) string {
	return fitNotice(
		fmt.Sprintf("Your game plays on %s instead of %s. To play it, close the game, switch the map on in the launcher "+
			"and press Play.", LevelDisplay(HostedLevel), LevelDisplay(level)),
		fmt.Sprintf("Your game plays on %s: yours lacks the map you chose. %s", LevelDisplay(HostedLevel), launcherFix),
		"Your game lacks the map you chose. "+launcherFix)
}

// launcherQueueText is a queue refusal's message (who: "You can't queue" or "<leader>'s party can't queue with you").
func launcherQueueText(level, who string) string {
	return fitNotice(
		fmt.Sprintf("%s: your game lacks the queue's map %s. %s", who, LevelDisplay(level), launcherFix),
		fmt.Sprintf("%s: your game lacks the queue's map. Close the game, switch it on in the launcher and press Play.", who),
		"Your game lacks the PvP queue's map. "+launcherFix)
}

// fitNotice is the first text that is a valid notice (NoticeText) and fits the notification's box, else the last.
func fitNotice(texts ...string) string {
	for _, raw := range texts {
		if t, err := NoticeText(raw); err == nil && fitsNoticeBox(t) {
			return t
		}
	}
	return texts[len(texts)-1]
}
