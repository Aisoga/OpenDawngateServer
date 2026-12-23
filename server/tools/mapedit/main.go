// Command mapedit runs the map editor's page and its backend (internal/mapedit) without the launcher and the game, for
// work on the page: the same page server and the same calls as in Start-Client (the checks, Save, Build into the output
// folder, the 3-D view), but no window and no Test. It is its own mapc, as Start-Client is (`mapedit --mapc <args>` runs
// internal/mapctool), so nothing is built at the start.
//
// Usage (from server\):
//
//	go run ./tools/mapedit -pages <page folder> -maps <dir> [-copy <copy>] [-out <dir>] [-cache <dir>]
//	                       [-addr 127.0.0.1:17890] [-mapc <mapc.exe>] [-open]
//
//	-pages  the page: the folder with editor.json, web\ and templates\ (a checkout's, or a release's map-editor\)
//	-maps   the folder of map packages (a scratch folder: the checkout's maps\ holds the user's own packages)
//	-copy   a game copy to read (the folder with game\Data), used by Build, the catalog checks, the props and the
//	        3-D view; never written (a pristine extract is fine). Without it those are off
//	-out    Build's output folder (default: out beside the maps folder)
//	-cache  the 3-D view's exports (default: <out>\3d); converted game art, never in git
//	-mapc   another mapc program (default: this program with --mapc)
//	-addr   where the page is served (this PC only); taken: the next ports are tried, then any free one
//	-open   open the page in the default browser
//
// It prints the page's address with its token. Ctrl+C ends it.
package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"

	"dawngate/server/internal/launcher"
	"dawngate/server/internal/mapctool"
	"dawngate/server/internal/mapedit"
)

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "--mapc" || os.Args[1] == "-mapc") {
		os.Exit(mapctool.Run(os.Args[2:], os.Stdout, os.Stderr))
	}
	var c mapedit.Config
	addr := flag.String("addr", launcher.DefaultMapEditorAddr, "the address to serve on (this PC only)")
	flag.StringVar(&c.Pages, "pages", "", "the page's folder (editor.json, web\\, templates\\)")
	flag.StringVar(&c.Maps, "maps", "", "the folder of map packages")
	flag.StringVar(&c.Copy, "copy", "", "the game copy to read")
	flag.StringVar(&c.Out, "out", "", "Build's output folder (default: out beside -maps)")
	flag.StringVar(&c.Cache, "cache", "", "the 3-D view's exports (default: <out>\\3d)")
	flag.StringVar(&c.Mapc, "mapc", "", "another mapc program (default: this one with --mapc)")
	open := flag.Bool("open", false, "open the page in the browser")
	flag.Parse()
	if err := run(*addr, c, *open); err != nil {
		log.Fatal("mapedit: ", err)
	}
}

func run(addr string, c mapedit.Config, open bool) (err error) {
	if c.Maps == "" {
		return errors.New("no -maps folder given")
	}
	if c.Maps, err = filepath.Abs(c.Maps); err != nil {
		return err
	}
	if c.Mapc == "" {
		if c.Mapc, err = os.Executable(); err != nil {
			return err
		}
		c.MapcArgs = []string{"--mapc"}
	}
	if c.Out == "" {
		c.Out = filepath.Join(filepath.Dir(c.Maps), "out")
	}
	if c.Cache == "" {
		c.Cache = filepath.Join(c.Out, "3d")
	}
	c.Out, _ = filepath.Abs(c.Out)
	c.Cache, _ = filepath.Abs(c.Cache)
	c.TestOff = "Test plays the map in the game, and tools/mapedit has no game: open the map editor from the launcher."
	end := make(chan os.Signal, 1)
	signal.Notify(end, os.Interrupt)
	url, stop, err := launcher.ServeMapEditor(addr, c.Pages, func() (http.Handler, error) {
		s, err := mapedit.NewServer(c)
		if err != nil {
			return nil, err // not s: a nil *Server in the interface isn't nil
		}
		return s, nil
	}, log.Printf)
	if err != nil {
		return err
	}
	log.Printf("maps %s, copy %q, mapc %s %v", c.Maps, c.Copy, c.Mapc, c.MapcArgs)
	fmt.Println(url)
	if open {
		openBrowser(url)
	}
	<-end
	stop()
	return nil
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		log.Printf("opening the browser: %v", err)
	}
}
