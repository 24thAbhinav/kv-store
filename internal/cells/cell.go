package cells

import (
	"encoding/binary"
	"errors"
)

type CellType uint8

const (
	TypeI64 CellType = 1
	TypeStr CellType = 2
)

type Cell struct {
	Type CellType
	I64  int64
	Str  []byte
}

// For TypeI64
// Type ||   data
// 1 byte || 8 bytes
// For TypeStr
// Type || length || data
// 1 byte || 4 bytes  || len(Data)

func (cell *Cell) Encode(toAppend []byte) []byte {
	switch cell.Type {
	case TypeI64:
		data := make([]byte, 9)

		data[0] = byte(cell.Type)
		binary.LittleEndian.PutUint64(data[1:], uint64(cell.I64))

		return append(toAppend, data...)

	case TypeStr:
		data := make([]byte, 5+len(cell.Str))

		data[0] = byte(cell.Type)
		binary.LittleEndian.PutUint32(data[1:5], uint32(len(cell.Str)))
		copy(data[5:], cell.Str)

		return append(toAppend, data...)
	}

	return toAppend
}

func (cell *Cell) Decode(data []byte) (rest []byte, err error) {
	if len(data) < 1 {
		return nil, errors.New("insufficient data")
	}

	typeByte := CellType(data[0])

	switch typeByte {
	case TypeI64:
		if len(data) < 9 {
			return nil, errors.New("insufficient data for int64")
		}

		cell.Type = TypeI64
		value := binary.LittleEndian.Uint64(data[1:9])
		cell.I64 = int64(value)

		return data[9:], nil

	case TypeStr:
		if len(data) < 5 {
			return nil, errors.New("insufficient data for string length")
		}

		length := binary.LittleEndian.Uint32(data[1:5])

		if uint64(length) > uint64(len(data)-5) {
			return nil, errors.New("insufficient data for string")
		}

		cell.Type = TypeStr
		cell.Str = data[5 : 5+int(length)]

		return data[5+int(length):], nil

	default:
		return nil, errors.New("unsupported cell type")
	}
}
