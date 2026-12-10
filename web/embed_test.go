package web

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// assetRef finds the src/href attributes of the page's imports. Only
// index.html imports assets; its scripts then stay inside the embedded files.
var assetRef = regexp.MustCompile(`(?:src|href)="([^"]+)"`)

// TestAssetsAreLocalAndEmbedded covers two promises of the page: it needs no
// external network access (phones reach it through Tailscale, but the page
// itself must not fetch anything outside the binary), and every referenced
// asset ships inside the binary so an upgrade never leaves a missing file.
func TestAssetsAreLocalAndEmbedded(t *testing.T) {
	page, err := fs.ReadFile(FS, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	refs := assetRef.FindAllStringSubmatch(string(page), -1)
	if len(refs) == 0 {
		t.Fatalf("index.html has no asset references; the regexp or the page changed")
	}
	for _, m := range refs {
		ref := m[1]
		if strings.Contains(ref, "://") || strings.HasPrefix(ref, "//") {
			t.Errorf("index.html imports external asset %q; the page must work offline", ref)
			continue
		}
		if _, err := fs.Stat(FS, ref); err != nil {
			t.Errorf("index.html references %q, which is not embedded: %v", ref, err)
		}
	}
}

// TestPageWiresTerminalRegions keeps the page's contract with app.js: the
// empty state, full-page terminal, right panel (Files/Git/Terminal),
// permission shelf and composer are the regions the script drives.
func TestPageWiresTerminalRegions(t *testing.T) {
	page, err := fs.ReadFile(FS, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`id="empty-state"`,
		`id="terminal-pane"`,
		`id="terminal"`,
		`id="right-panel"`,
		`id="rp-changes"`,
		`id="rp-files"`,
		`id="rp-graph"`,
		`id="rp-terminal"`,
		`id="rp-terminal-tabs"`,
		`id="rp-terminal-host"`,
		`id="btn-new-terminal"`,
		`id="prompt-input"`,
		`id="permission-shelf"`,
		`id="closed-section"`,
		`vendor/addon-search/addon-search.js`,
	} {
		if !strings.Contains(string(page), want) {
			t.Errorf("index.html is missing %q", want)
		}
	}
}

// TestVendoredVersionsAreRecorded pins the third-party versions claimed in the
// design doc and PR evidence.
func TestVendoredVersionsAreRecorded(t *testing.T) {
	for path, want := range map[string]string{
		"vendor/xterm/VERSION":        "5.5.0",
		"vendor/addon-fit/VERSION":    "0.10.0",
		"vendor/addon-search/VERSION": "0.15.0",
	} {
		data, err := fs.ReadFile(FS, path)
		if err != nil {
			t.Errorf("read %s: %v", path, err)
			continue
		}
		if !strings.Contains(string(data), want) {
			t.Errorf("%s does not record version %s", path, want)
		}
	}
}
