package project

import (
	"os"
	"strings"
	"testing"
)

// The README names the same addresses.
func TestReadme(t *testing.T) {
	b, err := os.ReadFile("../../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{Page, DiscordInvite} {
		if !strings.Contains(string(b), s) {
			t.Errorf("README.md doesn't name %s", s)
		}
	}
}
