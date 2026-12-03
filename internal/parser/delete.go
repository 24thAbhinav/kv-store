package parser

import "errors"

// INPUT:  "users WHERE id = 1"
//
//	OUTPUT: StmtDelete{
//	    table: "users",
//	    keys:  []NamedCell{{column: "id", value: cells.Cell{Type: cells.TypeI64, I64: 1}}},
//	}
func (p *Parser) parseDelete(out *StmtDelete) error {
	var ok bool
	if out.Table, ok = p.tryName(); !ok {
		return errors.New("expect table name")
	}
	return p.parseWhere(&out.Keys)
}
