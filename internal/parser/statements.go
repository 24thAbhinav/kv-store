package parser

import (
	"errors"
	"strings"

	"kvstore/internal/cells"
)

// INPUT:  A statement beginning with SELECT, CREATE TABLE, INSERT INTO,
//
//	UPDATE, or DELETE FROM.
//
// OUTPUT: The corresponding parsed statement AST.
func (p *Parser) parseStmt() (out interface{}, err error) {
	if p.tryKeyword("SELECT") {
		stmt := &StmtSelect{}
		err = p.parseSelect(stmt)
		out = stmt
	} else if p.tryKeyword("CREATE", "TABLE") {
		stmt := &StmtCreateTable{}
		err = p.parseCreateTable(stmt)
		out = stmt
	} else if p.tryKeyword("INSERT", "INTO") {
		stmt := &StmtInsert{}
		err = p.parseInsert(stmt)
		out = stmt
	} else if p.tryKeyword("UPDATE") {
		stmt := &StmtUpdate{}
		err = p.parseUpdate(stmt)
		out = stmt
	} else if p.tryKeyword("DELETE", "FROM") {
		stmt := &StmtDelete{}
		err = p.parseDelete(stmt)
		out = stmt
	} else {
		err = errors.New("unknown statement")
	}

	if err != nil {
		return nil, err
	}
	return out, nil
}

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

		if p.tryPunctuation("*") {
			out.Cols = append(out.Cols, "*")
			continue
		}

		// 		SELECT a * 4 - b, d + c FROM users;

		// can store expression trees:
		// Cols = [
		//     ExprBinOp(SUB, ...),
		//     ExprBinOp(ADD, ...)
		// ]
		expr, err := p.parseExpr()
		if err != nil {
			return err
		}

		out.Cols = append(out.Cols, expr)
	}

	if len(out.Cols) == 0 {
		return errors.New("expect column list")
	}

	var ok bool
	if out.Table, ok = p.tryName(); !ok {
		return errors.New("expect table name")
	}

	var err error
	out.Cond, err = p.parseWhere()

	return err
}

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
		var assignment ExprAssign
		if err := p.parseAssign(&assignment); err != nil {
			return err
		}
		out.Value = append(out.Value, assignment)

		if !p.tryPunctuation(",") {
			break
		}
	}
	var err error
	out.Cond, err = p.parseWhere()

	return err
}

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
	var err error
	out.Cond, err = p.parseWhere()

	return err
}

// sub for parseEqual since now we support expression on right hand side
func (p *Parser) parseAssign(out *ExprAssign) (err error) {
	var ok bool

	out.Column, ok = p.tryName()
	if !ok {
		return errors.New("expect column")
	}

	if !p.tryPunctuation("=") {
		return errors.New("expect =")
	}

	out.Expr, err = p.parseExpr()
	return err
}
