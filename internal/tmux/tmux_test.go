package tmux

import "testing"

func TestDefaultConfigFileHasRequiredOptions(t *testing.T) {
	for _, want := range []string{
		"terminal-overrides",
		"history-limit",
		"default-terminal",
		"remain-on-exit",
		"focus-events on",
	} {
		if !contains(DefaultConfigFile, want) {
			t.Errorf("DefaultConfigFile missing %q", want)
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestParsePaneInfo(t *testing.T) {
	cases := []struct {
		line string
		want SessionInfo
	}{
		{
			"120 36 0  4242 /home/sakura/code",
			SessionInfo{Cols: 120, Rows: 36, PanePID: 4242, CurrentPath: "/home/sakura/code"},
		},
		{
			// A dead pane carries its exit code; the directory may have spaces.
			"80 24 1 3 5151 /tmp/a b c",
			SessionInfo{Cols: 80, Rows: 24, Dead: true, ExitCode: 3, PanePID: 5151, CurrentPath: "/tmp/a b c"},
		},
	}
	for _, c := range cases {
		got, err := parsePaneInfo(c.line + "\n")
		if err != nil {
			t.Fatalf("parsePaneInfo(%q): %v", c.line, err)
		}
		if got != c.want {
			t.Errorf("parsePaneInfo(%q) = %+v, want %+v", c.line, got, c.want)
		}
	}
	if _, err := parsePaneInfo("120 36\n"); err == nil {
		t.Error("parsePaneInfo accepted a short line")
	}
}
