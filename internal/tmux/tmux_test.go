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
