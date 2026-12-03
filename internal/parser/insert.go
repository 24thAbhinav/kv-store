package parser

import (
	"errors"

	"kvstore/internal/cells"
)

// INPUT:  "users VALUES (1, 'Ada')"
//
//	OUTPUT: StmtInsert{
//	    table: "users",
//	    value: []cells.Cell{
//	        {Type: cells.TypeI64, I64: 1},
//	        {Type: cells.TypeStr, Str: []byte("Ada")},
//	    },
//	}
func (p *Parser) parseInsert(out *StmtInsert) error {
	var ok bool
	if out.Table, ok = p.tryName(); !ok {
		return errors.New("expect table name")
	}
	if !p.tryKeyword("VALUES") {
		return errors.New("expect VALUES")
	}
	if !p.tryPunctuation("(") {
		return errors.New("expect (")
	}

	for {
		var value cells.Cell
		if err := p.parseValue(&value); err != nil {
			return err
		}
		out.Value = append(out.Value, value)

		if p.tryPunctuation(",") {
			continue
		}
		if p.tryPunctuation(")") {
			return nil
		}
		return errors.New("expect , or )")
	}
}
