package cells

import (
	"bytes"
	"testing"
)

func TestCellEncodeDecodeI64(t *testing.T) {
	original := Cell{Type: TypeI64, I64: -42}
	encoded := original.EncodeVal([]byte("prefix"))

	var decoded Cell
	rest, err := decoded.DecodeVal(encoded[len("prefix"):])
	if err != nil {
		t.Fatalf("Decode() returned error: %v", err)
	}
	if len(rest) != 0 {
		t.Fatalf("Decode() rest = %v, want empty", rest)
	}
	if decoded.Type != TypeI64 || decoded.I64 != original.I64 {
		t.Errorf("decoded = %+v, want %+v", decoded, original)
	}
}

func TestCellEncodeDecodeString(t *testing.T) {
	original := Cell{Type: TypeStr, Str: []byte("hello")}
	encoded := original.EncodeVal(nil)

	var decoded Cell
	rest, err := decoded.DecodeVal(append(encoded, 0xff))
	if err != nil {
		t.Fatalf("Decode() returned error: %v", err)
	}
	if !bytes.Equal(decoded.Str, original.Str) {
		t.Errorf("decoded Str = %q, want %q", decoded.Str, original.Str)
	}
	if !bytes.Equal(rest, []byte{0xff}) {
		t.Errorf("Decode() rest = %v, want [255]", rest)
	}
}

func TestCellDecodeErrors(t *testing.T) {
	tests := []struct {
		name string
		data []byte
	}{
		{name: "empty", data: nil},
		{name: "truncated int64", data: []byte{byte(TypeI64)}},
		{name: "truncated string length", data: []byte{byte(TypeStr), 1}},
		{name: "truncated string", data: []byte{byte(TypeStr), 2, 0, 0, 0, 'a'}},
		{name: "unsupported type", data: []byte{99}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cell Cell
			if _, err := cell.DecodeVal(tt.data); err == nil {
				t.Fatal("Decode() returned nil error")
			}
		})
	}
}
