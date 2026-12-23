package launcher

import (
	"encoding/json"
	"net/http"
	"os"
	"sync"

	"dawngate/server/internal/tray"
)

// TrayTestFlag is the test hook for the tray icon: no icon is shown (the desktop is the player's own), what would be
// shown is written into the file it names, one JSON object a line, and the page's POST /api/tray picks a line of the
// menu or clicks a notification.
const TrayTestFlag = "test-tray"

// hookTray is the test hook's stand-in for the icon.
type hookTray struct {
	file string
	o    tray.Options
	mu   sync.Mutex
}

func (h *hookTray) write(v any) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	f, err := os.OpenFile(h.file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	b, _ := json.Marshal(v)
	_, err = f.Write(append(b, '\n'))
	return err
}

func (h *hookTray) Notify(n tray.Note) error { return h.write(map[string]any{"note": n}) }
func (h *hookTray) SetTip(tip string)        { h.write(map[string]any{"tip": tip}) }
func (h *hookTray) SetMuted(muted bool)      { h.write(map[string]any{"muted": muted}) }
func (h *hookTray) Close()                   { h.write(map[string]any{"closed": true}) }

// TrayTest is the page's POST /api/tray, with the test hook only: a line of the menu picked, a notification clicked, the
// icon clicked (once or twice), or the menu as it is now.
func (a *launcherApp) TrayTest(pick int, note, click string) ([]tray.Item, error) {
	h, ok := a.icon.(*hookTray)
	switch {
	case !ok:
		return nil, callErr(http.StatusNotFound, "Not in this version of the launcher.")
	case note != "":
		h.o.NoteClick(note)
	case pick != 0:
		h.o.Pick(pick)
	case click == "once":
		h.o.Click()
	case click == "twice":
		h.o.Open()
	}
	return h.o.Menu(), nil
}
