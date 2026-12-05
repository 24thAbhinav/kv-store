package cells

import (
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

var ErrOutOfRange = errors.New("out of range")

// these methods are for rowwise operations which use help of cell operations in cell.go
type Row []Cell

func (schema *Schema) NewRow() Row {
	return make(Row, len(schema.Cols))
}

// table_name | 0x00 | type | encoded_country | type | encoded_city | type | encoded_user_id
func (row Row) EncodeKey(schema *Schema) (key []byte) {
	key = append([]byte(schema.Table), 0x00)
	for _, colIndex := range schema.PKey {
		cell := row[colIndex]
		key = append(key, byte(cell.Type))
		key = cell.EncodeKey(key)
	}

	return append(key, 0x00)
}

func EncodeKeyPrefix(schema *Schema, prefix []Cell, positive bool) []byte {
	key := append([]byte(schema.Table), 0x00)

	for _, cell := range prefix {
		key = append(key, byte(cell.Type))
		key = cell.EncodeKey(key)
	}

	if positive {
		key = append(key, 0xff)
	}

	return key
}

func (row Row) EncodeVal(schema *Schema) (val []byte) {
	for colIndex := 0; colIndex < len(schema.Cols); colIndex++ {
		if !slices.Contains(schema.PKey, colIndex) {
			val = row[colIndex].EncodeVal(val)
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

		data, err = row[colIndex].DecodeVal(data)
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

	if len(key) < len(schema.Table)+1 {
		return ErrOutOfRange
	}

	prefix := schema.Table + "\x00"
	if len(key) < len(prefix) || string(key[:len(prefix)]) != prefix {
		return ErrOutOfRange
	}

	data := key[len(prefix):]

	for _, colIndex := range schema.PKey {

		if len(data) < 1 {
			return errors.New("missing cell type in key")
		}
		row[colIndex].Type = CellType(data[0])
		data = data[1:]
		data, err = row[colIndex].DecodeKey(data)
		if err != nil {
			return err
		}
	}

	if len(data) != 1 || data[0] != 0x00 {
		return errors.New("invalid key terminator")

	}

	return nil
}
