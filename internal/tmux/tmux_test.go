package tmux

import "testing"

func TestQuoteSingle(t *testing.T) {
	cases := map[string]string{
		"/home/sakura/.local/bin/claude": "'/home/sakura/.local/bin/claude'",
		"it's":                           `'it'\''s'`,
		"a b":                            "'a b'",
		"":                               "''",
		"/tmp/fifo with spaces":          "'/tmp/fifo with spaces'",
		"quote'and'several":              `'quote'\''and'\''several'`,
	}
	for in, want := range cases {
		if got := QuoteSingle(in); got != want {
			t.Errorf("QuoteSingle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDefaultConfigFileHasRequiredOptions(t *testing.T) {
	for _, want := range []string{
		"terminal-overrides",
		"history-limit",
		"default-terminal",
		"remain-on-exit",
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
