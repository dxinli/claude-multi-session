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
