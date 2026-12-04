package session

import (
	"bytes"
	"strings"
	"testing"
)

func TestRingKeepsMostRecentBytes(t *testing.T) {
	r := NewRing(20)
	r.Write([]byte("0123456789"))
	r.Write([]byte("abcdefghij"))

	got := r.Snapshot()
	if len(got) != 20 {
		t.Fatalf("Snapshot length = %d, want 20", len(got))
	}
	if string(got) != "0123456789abcdefghij" {
		t.Fatalf("Snapshot = %q, want %q", got, "0123456789abcdefghij")
	}
	if r.Total() != 20 {
		t.Fatalf("Total = %d, want 20", r.Total())
	}
}

func TestRingWriteLargerThanCapacity(t *testing.T) {
	r := NewRing(8)
	r.Write([]byte("abcdefghijkl"))

	if got := string(r.Snapshot()); got != "efghijkl" {
		t.Fatalf("Snapshot = %q, want %q", got, "efghijkl")
	}
}

func TestRingWriteLargerThanCapacityAndFullOfText(t *testing.T) {
	r := NewRing(10)
	r.Write([]byte("0123456789abcdefghij"))
	if got := string(r.Snapshot()); got != "abcdefghij" {
		t.Fatalf("Snapshot = %q, want %q", got, "abcdefghij")
	}
}

func TestRingSnapshotStartsAtRuneBoundary(t *testing.T) {
	r := NewRing(10)
	// "你" is E4 BD A0. Capacity 10 rotates the start into the rune's middle;
	// the half rune is dropped rather than replayed.
	r.Write([]byte("abc\xe4\xbd\xa0xyz123456"))
	if got := string(r.Snapshot()); got != "xyz123456" {
		t.Fatalf("Snapshot = %q, want %q", got, "xyz123456")
	}
}

func TestRingSnapshotStartsAtEscapeSequence(t *testing.T) {
	r := NewRing(10)
	r.Write([]byte("plain text\x1b[31mred\x1b[0m"))
	data := r.Snapshot()
	// Rotation lands inside the CSI parameters; the snapshot starts at ESC.
	if !bytes.HasPrefix(data, []byte("\x1b[")) {
		t.Fatalf("snapshot does not start at an escape: %q", data)
	}
}

func TestTrimPartialCSI(t *testing.T) {
	got := TrimToEscapeBoundary([]byte("hello\x1b[31"))
	want := "hello"
	if string(got) != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestTrimPartialOSC(t *testing.T) {
	got := TrimToEscapeBoundary([]byte("hello\x1b]0;title"))
	want := "hello"
	if string(got) != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestTrimCompleteSequencesKept(t *testing.T) {
	in := "hello\x1b[31mred\x1b[0m"
	if got := string(TrimToEscapeBoundary([]byte(in))); got != in {
		t.Fatalf("got %q, want %q", got, in)
	}
}

func TestTrimCutsAtLastClearScreen(t *testing.T) {
	var b strings.Builder
	b.WriteString("old line one\r\nold line two\r\n")
	b.WriteString("\x1b[2J\x1b[H")
	b.WriteString("new screen\r\n")
	got := string(TrimToEscapeBoundary([]byte(b.String())))
	if strings.Contains(got, "old line") {
		t.Fatalf("replay contains cleared output: %q", got)
	}
	if !strings.HasSuffix(got, "new screen\r\n") || !strings.HasPrefix(got, "\x1b[2J") {
		t.Fatalf("replay does not start at the clear redraw: %q", got)
	}
}

func TestTrimDoesNotCutWithoutClearScreen(t *testing.T) {
	in := "line one\r\nline two\x1b[Hmore\r\n"
	if got := string(TrimToEscapeBoundary([]byte(in))); got != in {
		t.Fatalf("got %q, want unchanged %q", got, in)
	}
}

func TestTrimCutsEvenWhenTailIsShort(t *testing.T) {
	got := TrimToEscapeBoundary([]byte("x\x1b[2J\nabc"))
	if string(got) != "\x1b[2J\nabc" {
		t.Fatalf("got %q, want %q", got, "\x1b[2J\nabc")
	}
}
