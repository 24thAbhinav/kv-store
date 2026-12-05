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

// separation is done here for keys and value encoding to make sure after encoding the keys represent their sorted order

// For TypeI64
// Type ||   data
// 1 byte || 8 bytes
// For TypeStr
// Type || length || data
// 1 byte || 4 bytes  || len(Data)

// we use big endian because it puts the msb first and flip the left most byte (signed byte) so negatives (1->0) always come before the positves (0->1)

//return binary.BigEndian.AppendUint64(
// 	out,
// 	uint64(cell.I64)^(1<<63),
// )
// -1: 11111111...11111111
// XOR 10000000...00000000
//     -------------------
//     01111111...11111111

//  0: 00000000...00000000
// XOR 10000000...00000000
//     -------------------
//     10000000...00000000

//	1: 00000000...00000001
//
// XOR 10000000...00000000
//
//	-------------------
//	10000000...00000001

// for easy sorting using bytes.Compare
func (cell *Cell) EncodeKey(out []byte) []byte {
	switch cell.Type {
	case TypeI64:
		return binary.BigEndian.AppendUint64(
			out,
			uint64(cell.I64)^(1<<63),
		)
	case TypeStr:
		return encodeStrKey(out, cell.Str)
	}
	return out
}

// - If ch is 0x00, we append 0x01 0x01.
// - If ch is 0x01, we append 0x01 0x02.
// - Otherwise, we append the original byte.
// At the end, we append 0x00 to mark the end of the string.

func encodeStrKey(toAppend []byte, input []byte) []byte {
	for _, ch := range input {
		if ch == 0x00 || ch == 0x01 {
			toAppend = append(toAppend, 0x01, ch+1)
		} else {
			toAppend = append(toAppend, ch)
		}
	}

	return append(toAppend, 0x00)
}

// Decodes a key using the cell's type, which is known from the schema.
func (cell *Cell) DecodeKey(data []byte) (rest []byte, err error) {
	switch cell.Type {
	case TypeI64:
		// An encoded int64 occupies exactly 8 bytes.
		if len(data) < 8 {
			return nil, errors.New("insufficient data for int64 key")
		}

		// Reverse BigEndian encoding and flip the sign bit back.
		value := binary.BigEndian.Uint64(data[:8]) ^ (1 << 63)
		cell.I64 = int64(value)

		return data[8:], nil

	case TypeStr:
		// Decode the null-terminated, escaped string.
		decoded, remaining, err := decodeStrKey(data)
		if err != nil {
			return nil, err
		}

		cell.Str = decoded
		return remaining, nil

	default:
		return nil, errors.New("unsupported cell type")
	}
}

// Decodes an escaped, null-terminated string.
// 0x01 0x01 -> 0x00
// 0x01 0x02 -> 0x01
// 0x00      -> end of string
func decodeStrKey(data []byte) (out []byte, rest []byte, err error) {
	for i := 0; i < len(data); i++ {
		ch := data[i]

		switch ch {
		case 0x00:
			// Found the end of the string.
			// Return the decoded bytes and whatever follows.
			return out, data[i+1:], nil

		case 0x01:
			// 0x01 is an escape byte. Read the next byte.
			if i+1 >= len(data) {
				return nil, nil, errors.New("incomplete escape sequence")
			}

			next := data[i+1]

			switch next {
			case 0x01:
				out = append(out, 0x00)
			case 0x02:
				out = append(out, 0x01)
			default:
				return nil, nil, errors.New("invalid escape sequence")
			}

			i++ // Skip the escaped byte.

		default:
			out = append(out, ch)
		}
	}

	return nil, nil, errors.New("missing string terminator")
}

func (cell *Cell) EncodeVal(toAppend []byte) []byte {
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

func (cell *Cell) DecodeVal(data []byte) (rest []byte, err error) {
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
