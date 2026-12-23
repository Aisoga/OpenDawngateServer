// Command modedit runs the mod editor's page and its backend (internal/modedit) without the launcher and the game, for
// work on the page: the same page server and the same calls as in Start-Client, but no window and no Test. It is its own
// mod compiler, as Start-Client is (`modedit --modc <args>` runs internal/modctool), so nothing is built at the start.
//
// Usage (from server\):
//
//	go run ./tools/modedit --mods <dir> [--copy <copy>] [--pages <page folder>] [--data <dir>] [--addr 127.0.0.1:17892]
//
//	--mods   the folder of mods, which the page changes (a folder of its own, not the one of a client that is played)
//	--copy   the player's set-up game copy (the folder with game\Data); only read. Without it no mod can be checked
//	--pages  the page: the folder with editor.json, web\ and templates\ (default: ..\modedit, the checkout's)
//	--data   the backend's own folder: drafts, deleted mods, pictures, scratch (default: mod-editor-data beside --mods)
//	--addr   where the page is served (this PC only); taken: the next ports are tried, then any free one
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
	"os/signal"
	"path/filepath"

	"dawngate/server/internal/launcher"
	"dawngate/server/internal/modctool"
	"dawngate/server/internal/modedit"
)

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "--modc" || os.Args[1] == "-modc") {
		os.Exit(modctool.Run(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	c := modedit.Config{Args: []string{"--modc"}, Logf: log.Printf}
	flag.StringVar(&c.Mods, "mods", "", "the folder of mods, which the page changes")
	flag.StringVar(&c.Copy, "copy", "", "the set-up game copy to read (the folder with game\\Data)")
	flag.StringVar(&c.Pages, "pages", filepath.Join("..", "modedit"), "the page's folder (editor.json, web\\, templates\\)")
	flag.StringVar(&c.Data, "data", "", "the backend's own folder (default: mod-editor-data beside --mods)")
	addr := flag.String("addr", launcher.DefaultModEditorAddr, "the address to serve on (this PC only)")
	flag.Parse()
	if err := run(*addr, c); err != nil {
		log.Fatal("modedit: ", err)
	}
}

func run(addr string, c modedit.Config) (err error) {
	if c.Mods == "" || flag.NArg() > 0 {
		return errors.New("usage: modedit --mods <dir> [--copy <copy>] [--pages <page folder>] [--data <dir>] [--addr <ip:port>]")
	}
	if c.Exe, err = os.Executable(); err != nil {
		return err
	}
	if c.Data == "" {
		c.Data = filepath.Join(filepath.Dir(filepath.Clean(c.Mods)), "mod-editor-data")
	}
	for _, p := range []*string{&c.Mods, &c.Copy, &c.Pages, &c.Data} {
		if *p != "" {
			if *p, err = filepath.Abs(*p); err != nil {
				return err
			}
		}
	}
	end := make(chan os.Signal, 1)
	signal.Notify(end, os.Interrupt)
	url, stop, err := launcher.ServeModEditor(addr, c.Pages, func(version string) http.Handler {
		c.Version = version
		return modedit.New(c)
	}, log.Printf)
	if err != nil {
		return err
	}
	fmt.Println(url)
	<-end
	stop()
	return nil
}
