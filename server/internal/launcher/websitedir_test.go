package launcher

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// web_site_dir and web_pages: in the template with their defaults (no folder, the pages on), dgserver's flags only
// with a website, the same defaults for an ini of an earlier release without the keys.
func TestReadWebsiteSiteDir(t *testing.T) {
	cfg, _, err := LoadOrCreate(filepath.Join(t.TempDir(), ServerConfigName), ServerConfigText)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"web_site_dir", "web_pages"} {
		if _, ok := cfg[k]; !ok || !containsKey(k) {
			t.Errorf("key %s: in the template %v, known %v", k, ok, containsKey(k))
		}
	}
	if w, err := ReadWebsite(cfg); err != nil || w.SiteDir != "" || w.PagesOff || strings.Join(w.Flags(), " ") != "--web-port 443" {
		t.Errorf("the template: %+v %v %v", w, w.Flags(), err)
	}
	for _, c := range []struct {
		cfg  Config
		want string
	}{
		{Config{}, "--web-port 443"}, // an earlier release's ini
		{Config{"web_site_dir": " D:\\site\\current ", "web_pages": "off"},
			"--web-port 443 --web-site-dir D:\\site\\current --web-pages off"},
		{Config{"web_pages": "off", "web_port": "8443"}, "--web-port 8443 --web-pages off"},
		{Config{"web_pages": "on", "web_site_dir": "site"}, "--web-port 443 --web-site-dir site"},
		{Config{"web_site_dir": "site", "web_pages": "off", "web_port": "0"}, "--web-port 0"}, // no website
		{Config{"web_proxy": "on", "web_port": "8095", "web_domain": "play.example.org", "web_site_dir": "/srv/site",
			"web_pages": "off"}, "--web-port 8095 --web-site-dir /srv/site --web-pages off --web-domain play.example.org --web-proxy"},
	} {
		w, err := ReadWebsite(c.cfg)
		if err != nil || strings.Join(w.Flags(), " ") != c.want {
			t.Errorf("%v: %v %v, want %s", c.cfg, w.Flags(), err, c.want)
		}
	}
	if _, err := ReadWebsite(Config{"web_pages": "maybe"}); err == nil || !strings.Contains(err.Error(), "use on or off") {
		t.Errorf("web_pages = maybe: %v", err)
	}
}

func containsKey(k string) bool {
	for _, x := range serverKeys {
		if x == k {
			return true
		}
	}
	return false
}

// Start-Server takes web_site_dir relative to its own folder and stops on a folder that isn't there.
func TestStartServerSiteDirMissing(t *testing.T) {
	dir := release(t)
	cfg := filepath.Join(dir, ServerConfigName)
	if code, _ := run(t, RunServer, dir, "--check", "--non-interactive"); code != 1 {
		t.Fatalf("--check: exit %d", code)
	}
	for k, v := range map[string]string{"address": testAddress, "web_site_dir": "mysite", "web_pages": "off"} {
		if err := SetKey(cfg, k, v); err != nil {
			t.Fatal(err)
		}
	}
	code, out := run(t, RunServer, dir, "--check", "--non-interactive")
	if code != 1 || !strings.Contains(out, "web_site_dir = mysite: there is no folder "+filepath.Join(dir, "mysite")) {
		t.Errorf("a missing folder: exit %d\n%s", code, out)
	}
	if err := os.Mkdir(filepath.Join(dir, "mysite"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, out := run(t, RunServer, dir, "--check", "--non-interactive"); strings.Contains(out, "web_site_dir") {
		t.Errorf("an existing folder:\n%s", out)
	}
}
