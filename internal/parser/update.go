package parser

import "errors"

// INPUT:  "users SET name = 'Grace' WHERE id = 1"
//
//	OUTPUT: StmtUpdate{
//	    table: "users",
//	    keys:  []NamedCell{{column: "id", value: cells.Cell{Type: cells.TypeI64, I64: 1}}},
//	    value: []NamedCell{{column: "name", value: cells.Cell{Type: cells.TypeStr, Str: []byte("Grace")}}},
//	}
func (p *Parser) parseUpdate(out *StmtUpdate) error {
	var ok bool
	if out.Table, ok = p.tryName(); !ok {
		return errors.New("expect table name")
	}
	if !p.tryKeyword("SET") {
		return errors.New("expect SET")
	}

	for {
		var assignment NamedCell
		if err := p.parseEqual(&assignment); err != nil {
			return err
		}
		out.Value = append(out.Value, assignment)

		if !p.tryPunctuation(",") {
			break
		}
	}

	return p.parseWhere(&out.Keys)
}
