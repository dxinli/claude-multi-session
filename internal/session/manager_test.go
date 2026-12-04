package session

import "testing"

func TestUniqueName(t *testing.T) {
	cases := []struct {
		base  string
		taken []string
		want  string
	}{
		{"api", nil, "api"},
		{"api", []string{"web"}, "api"},
		{"api", []string{"api"}, "api-2"},
		{"api", []string{"api", "api-2"}, "api-3"},
		{"api", []string{"api-2"}, "api"},
	}
	for _, c := range cases {
		if got := UniqueName(c.base, c.taken); got != c.want {
			t.Errorf("UniqueName(%q, %v) = %q, want %q", c.base, c.taken, got, c.want)
		}
	}
}

func TestNewIDIsUUIDv4(t *testing.T) {
	id := newID()
	if len(id) != 36 {
		t.Fatalf("id = %q, want 36 chars", id)
	}
	if id[14] != '4' {
		t.Fatalf("id = %q, want version 4", id)
	}
	if c := id[19]; c != '8' && c != '9' && c != 'a' && c != 'b' {
		t.Fatalf("id = %q, want variant bits", id)
	}
	if id == newID() {
		t.Fatal("newID returned the same value twice")
	}
}
