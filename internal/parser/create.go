package parser

import (
	"errors"
	"strings"

	"kvstore/internal/cells"
)

// INPUT:  "users (id INT, name STRING, PRIMARY KEY (id))"
//
//	OUTPUT: StmtCreatTable{
//	    table: "users",
//	    cols: []cells.Column{
//	        {Name: "id", Type: cells.TypeI64},
//	        {Name: "name", Type: cells.TypeStr},
//	    },
//	    pkey: []string{"id"},
//	}
func (p *Parser) parseCreateTable(out *StmtCreateTable) error {
	var ok bool
	if out.Table, ok = p.tryName(); !ok {
		return errors.New("expect table name")
	}
	if !p.tryPunctuation("(") {
		return errors.New("expect (")
	}

	for {
		if p.tryKeyword("PRIMARY", "KEY") {
			if err := p.parsePrimaryKey(out); err != nil {
				return err
			}
			if !p.tryPunctuation(")") {
				return errors.New("expect )")
			}
			return nil
		}

		column, ok := p.tryName()
		if !ok {
			return errors.New("expect column name")
		}
		typeName, ok := p.tryName()
		if !ok {
			return errors.New("expect column type")
		}

		columnType, err := parseColumnType(typeName)
		if err != nil {
			return err
		}
		out.Cols = append(out.Cols, cells.Column{Name: column, Type: columnType})

		if p.tryPunctuation(",") {
			continue
		}
		if p.tryPunctuation(")") {
			return nil
		}
		return errors.New("expect , or )")
	}
}

// INPUT:  "(id, tenant)"
//
// OUTPUT: out.pkey = []string{"id", "tenant"}
func (p *Parser) parsePrimaryKey(out *StmtCreateTable) error {
	if !p.tryPunctuation("(") {
		return errors.New("expect ( after PRIMARY KEY")
	}

	for {
		column, ok := p.tryName()
		if !ok {
			return errors.New("expect primary key column")
		}
		out.Pkey = append(out.Pkey, column)

		if p.tryPunctuation(",") {
			continue
		}
		if p.tryPunctuation(")") {
			return nil
		}
		return errors.New("expect , or ) in PRIMARY KEY")
	}
}

// INPUT:  "INT"
// OUTPUT: cells.TypeI64
func parseColumnType(name string) (cells.CellType, error) {
	switch strings.ToUpper(name) {
	case "INT", "I64", "INTEGER":
		return cells.TypeI64, nil
	case "STR", "STRING", "TEXT":
		return cells.TypeStr, nil
	default:
		return 0, errors.New("unsupported column type")
	}
}
