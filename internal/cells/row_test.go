package cells

import (
	"bytes"
	"testing"
)

func TestRowEncodeKeyAndValue(t *testing.T) {
	schema := Schema{
		Table: "users",
		Cols: []Column{
			{Name: "id", Type: TypeI64},
			{Name: "tenant", Type: TypeStr},
			{Name: "name", Type: TypeStr},
		},
		PKey: []int{0, 1},
	}
	row := Row{
		{Type: TypeI64, I64: 7},
		{Type: TypeStr, Str: []byte("acme")},
		{Type: TypeStr, Str: []byte("Ada")},
	}

	key := row.EncodeKey(&schema)
	var wantKey []byte
	wantKey = append(wantKey, []byte("users\x00")...)
	id := Cell{Type: TypeI64, I64: 7}
	tenant := Cell{Type: TypeStr, Str: []byte("acme")}
	wantKey = append(wantKey, byte(id.Type))
	wantKey = id.EncodeKey(wantKey)
	wantKey = append(wantKey, byte(tenant.Type))
	wantKey = tenant.EncodeKey(wantKey)
	wantKey = append(wantKey, 0x00)
	if !bytes.Equal(key, wantKey) {
		t.Errorf("key = %v, want %v", key, wantKey)
	}

	value := row.EncodeVal(&schema)
	name := Cell{Type: TypeStr, Str: []byte("Ada")}
	wantValue := name.EncodeVal(nil)
	if !bytes.Equal(value, wantValue) {
		t.Errorf("value = %v, want %v", value, wantValue)
	}
}

func TestRowDecodeKeyWithCompositePrimaryKey(t *testing.T) {
	schema := Schema{
		Table: "users",
		Cols: []Column{
			{Name: "id", Type: TypeI64},
			{Name: "tenant", Type: TypeStr},
		},
		PKey: []int{0, 1},
	}
	original := Row{
		{Type: TypeI64, I64: 7},
		{Type: TypeStr, Str: []byte("acme")},
	}

	decoded := schema.NewRow()
	if err := decoded.DecodeKey(&schema, original.EncodeKey(&schema)); err != nil {
		t.Fatalf("DecodeKey() returned error: %v", err)
	}
	if decoded[0].Type != TypeI64 || decoded[0].I64 != original[0].I64 {
		t.Errorf("decoded id = %+v, want %+v", decoded[0], original[0])
	}
	if decoded[1].Type != TypeStr || !bytes.Equal(decoded[1].Str, original[1].Str) {
		t.Errorf("decoded tenant = %+v, want %+v", decoded[1], original[1])
	}
}

func TestRowDecodeKeyRejectsInvalidData(t *testing.T) {
	schema := Schema{
		Table: "users",
		Cols:  []Column{{Name: "id", Type: TypeI64}},
		PKey:  []int{0},
	}
	row := schema.NewRow()

	if err := row.DecodeKey(&schema, []byte("orders\x00")); err == nil {
		t.Fatal("DecodeKey() returned nil error for invalid table prefix")
	}

	keyRow := Row{{Type: TypeI64, I64: 7}}
	key := append([]byte{}, keyRow.EncodeKey(&schema)...)
	key = append(key, 0xff)
	if err := row.DecodeKey(&schema, key); err == nil {
		t.Fatal("DecodeKey() returned nil error for trailing bytes")
	}
}

func TestRowDecodeKeyPropagatesCellError(t *testing.T) {
	schema := Schema{
		Table: "users",
		Cols:  []Column{{Name: "id", Type: TypeI64}},
		PKey:  []int{0},
	}
	row := schema.NewRow()

	err := row.DecodeKey(&schema, []byte("users\x00\x01"))
	if err == nil {
		t.Fatal("DecodeKey() returned nil error for truncated cell")
	}
}

func TestRowDecodeVal(t *testing.T) {
	schema := Schema{
		Table: "users",
		Cols: []Column{
			{Name: "id", Type: TypeI64},
			{Name: "tenant", Type: TypeStr},
			{Name: "name", Type: TypeStr},
		},
		PKey: []int{0},
	}
	original := Row{
		{Type: TypeI64, I64: 7},
		{Type: TypeStr, Str: []byte("acme")},
		{Type: TypeStr, Str: []byte("Ada")},
	}
	decoded := Row{
		original[0],
		{},
		{},
	}

	if err := decoded.DecodeVal(&schema, original.EncodeVal(&schema)); err != nil {
		t.Fatalf("DecodeVal() returned error: %v", err)
	}
	if decoded[0].Type != original[0].Type || decoded[0].I64 != original[0].I64 {
		t.Errorf("primary key cell = %+v, want %+v", decoded[0], original[0])
	}
	if !bytes.Equal(decoded[1].Str, original[1].Str) {
		t.Errorf("tenant = %q, want %q", decoded[1].Str, original[1].Str)
	}
	if !bytes.Equal(decoded[2].Str, original[2].Str) {
		t.Errorf("name = %q, want %q", decoded[2].Str, original[2].Str)
	}
}

func TestRowDecodeValRejectsTrailingData(t *testing.T) {
	schema := Schema{
		Cols: []Column{{Name: "id", Type: TypeI64}},
		PKey: []int{},
	}
	row := schema.NewRow()
	data := append((&Cell{Type: TypeI64, I64: 7}).EncodeVal(nil), 0xff)

	if err := row.DecodeVal(&schema, data); err == nil {
		t.Fatal("DecodeVal() returned nil error for trailing data")
	}
}
