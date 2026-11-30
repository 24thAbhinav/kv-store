package cells

import (
	"bytes"
	"errors"
	"slices"
)

type Column struct {
	Name string
	Type CellType
}

type Schema struct {
	Table string
	Cols  []Column
	PKey  []int
}

type Row []Cell

func (schema *Schema) NewRow() Row {
	return make(Row, len(schema.Cols))
}

// tablename\0 [pk1 bytes] [pk2  bytes]
func (row Row) EncodeKey(schema *Schema) (key []byte) {
	key = append([]byte(schema.Table), 0x00)
	for _, colIndex := range schema.PKey {
		key = row[colIndex].Encode(key)
	}
	return key
}

func (row Row) EncodeVal(schema *Schema) (val []byte) {
	for colIndex := 0; colIndex < len(schema.Cols); colIndex++ {
		if !slices.Contains(schema.PKey, colIndex) {
			val = row[colIndex].Encode(val)
		}
	}
	return val
}

func (row Row) DecodeVal(schema *Schema, val []byte) (err error) {
	data := val
	for colIndex := 0; colIndex < len(schema.Cols); colIndex++ {
		if slices.Contains(schema.PKey, colIndex) {
			continue
		}

		data, err = row[colIndex].Decode(data)
		if err != nil {
			return err
		}
	}

	if len(data) != 0 {
		return errors.New("unexpected trailing bytes in value")
	}

	return nil
}

func (row Row) DecodeKey(schema *Schema, key []byte) (err error) {
	prefix := append([]byte(schema.Table), 0x00)

	if !bytes.HasPrefix(key, prefix) {
		return errors.New("invalid table prefix")
	}

	data := key[len(prefix):]

	for _, colIndex := range schema.PKey {
		var rest []byte
		rest, err = row[colIndex].Decode(data)
		if err != nil {
			return err
		}
		data = rest
	}

	if len(data) != 0 {
		return errors.New("unexpected trailing bytes in key")
	}

	return nil
}
