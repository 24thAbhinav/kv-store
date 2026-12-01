package parser

import "testing"

func TestSkipSpaces(t *testing.T) {
	p := NewParser(" \t\nvalue")

	p.skipSpaces()

	if p.pos != 3 {
		t.Fatalf("skipSpaces() pos = %d, want 3", p.pos)
	}
	if p.buf[p.pos] != 'v' {
		t.Errorf("skipSpaces() stopped at %q, want 'v'", p.buf[p.pos])
	}
}

func TestSkipSpacesAtEnd(t *testing.T) {
	p := NewParser("value \t")
	p.pos = len("value")

	p.skipSpaces()

	if p.pos != len(p.buf) {
		t.Fatalf("skipSpaces() pos = %d, want %d", p.pos, len(p.buf))
	}
}
