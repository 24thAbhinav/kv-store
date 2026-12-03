package parser

import "errors"

// INPUT:  "a,b FROM t WHERE c=1"
//
//	OUTPUT: StmtSelect{
//	    table: "t",
//	    cols:  []string{"a", "b"},
//	    keys:  []NamedCell{{column: "c", value: Cell{Type: TypeI64, I64: 1}}},
//	}
func (p *Parser) parseSelect(out *StmtSelect) error {
	for !p.tryKeyword("FROM") {
		if len(out.Cols) > 0 && !p.tryPunctuation(",") {
			return errors.New("expect comma")
		}

		if name, ok := p.tryName(); ok {
			out.Cols = append(out.Cols, name)
		} else {
			return errors.New("expect column")
		}
	}

	if len(out.Cols) == 0 {
		return errors.New("expect column list")
	}

	var ok bool
	if out.Table, ok = p.tryName(); !ok {
		return errors.New("expect table name")
	}

	return p.parseWhere(&out.Keys)
}
