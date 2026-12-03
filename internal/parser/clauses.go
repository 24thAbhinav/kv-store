package parser

import "errors"

// Parses one WHERE condition.
//
// INPUT:  "c=1"
// OUTPUT: NamedCell{column: "c", value: Cell{Type: TypeI64, I64: 1}}
func (p *Parser) parseEqual(out *NamedCell) error {
	var ok bool
	out.Column, ok = p.tryName()
	if !ok {
		return errors.New("expect column")
	}
	if !p.tryPunctuation("=") {
		return errors.New("expect =")
	}
	return p.parseValue(&out.Value)
}

// Parses WHERE conditions joined by AND.
//
// INPUT:  "WHERE c=1 AND d='e'"
//
//	OUTPUT: []NamedCell{
//	            {column: "c", value: Cell{Type: TypeI64, I64: 1}},
//	            {column: "d", value: Cell{Type: TypeStr, Str: []byte("e")}},
//	        }
func (p *Parser) parseWhere(out *[]NamedCell) error {
	if !p.tryKeyword("WHERE") {
		return errors.New("expect WHERE")
	}

	for {
		var item NamedCell
		if err := p.parseEqual(&item); err != nil {
			return err
		}

		*out = append(*out, item)
		if !p.tryKeyword("AND") {
			break
		}
	}

	return nil
}
