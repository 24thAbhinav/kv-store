package parser

import (
	"bytes"
	"testing"

	"kvstore/internal/cells"
	"kvstore/internal/db"
)

func TestSkipSpaces(t *testing.T) {
	p := NewParser(" \t\nvalue")

	p.skipSpaces()

	if p.pos != 3 {
		t.Fatalf("skipSpaces() pos = %d, want 3", p.pos)
	}
	if p.buf[p.pos] != 'v' {
		t.Errorf("skipSpaces() stopped at %q, want 'v'", p.buf[p.pos])
	}
}

func TestSkipSpacesAtEnd(t *testing.T) {
	p := NewParser("value \t")
	p.pos = len("value")

	p.skipSpaces()

	if p.pos != len(p.buf) {
		t.Fatalf("skipSpaces() pos = %d, want %d", p.pos, len(p.buf))
	}
}

func TestParseSelectStatement(t *testing.T) {
	stmt := parseStatement(t, "SELECT id, name FROM users WHERE id = 1")

	selectStmt, ok := stmt.(*StmtSelect)
	if !ok {
		t.Fatalf("statement type = %T, want *StmtSelect", stmt)
	}
	if selectStmt.Table != "users" {
		t.Errorf("Table = %q, want users", selectStmt.Table)
	}
	if len(selectStmt.Cols) != 2 || selectStmt.Cols[0] != "id" || selectStmt.Cols[1] != "name" {
		t.Errorf("Cols = %v, want [id name]", selectStmt.Cols)
	}
	condition, ok := selectStmt.Cond.(*ExprBinOp)
	if !ok || condition.Op != db.OP_EQ || condition.Left != "id" {
		t.Errorf("Cond = %#v, want id = 1", selectStmt.Cond)
	}
	value, ok := condition.Right.(*cells.Cell)
	if !ok || value.I64 != 1 {
		t.Errorf("condition value = %#v, want 1", condition.Right)
	}
}

func TestParseCreateTableStatement(t *testing.T) {
	stmt := parseStatement(t, "CREATE TABLE users (id INT, name STRING, PRIMARY KEY (id))")

	createStmt, ok := stmt.(*StmtCreateTable)
	if !ok {
		t.Fatalf("statement type = %T, want *StmtCreatTable", stmt)
	}
	if createStmt.Table != "users" {
		t.Errorf("Table = %q, want users", createStmt.Table)
	}
	if len(createStmt.Cols) != 2 {
		t.Fatalf("Cols = %d, want 2", len(createStmt.Cols))
	}
	if createStmt.Cols[0].Type != cells.TypeI64 || createStmt.Cols[1].Type != cells.TypeStr {
		t.Errorf("column types = %+v, want int64/string", createStmt.Cols)
	}
	if len(createStmt.Pkey) != 1 || createStmt.Pkey[0] != "id" {
		t.Errorf("Pkey = %v, want [id]", createStmt.Pkey)
	}
}

func TestParseInsertStatement(t *testing.T) {
	stmt := parseStatement(t, "INSERT INTO users VALUES (1, 'Ada')")

	insertStmt, ok := stmt.(*StmtInsert)
	if !ok {
		t.Fatalf("statement type = %T, want *StmtInsert", stmt)
	}
	if insertStmt.Table != "users" {
		t.Errorf("Table = %q, want users", insertStmt.Table)
	}
	if len(insertStmt.Value) != 2 {
		t.Fatalf("value cells = %d, want 2", len(insertStmt.Value))
	}
	if insertStmt.Value[0].Type != cells.TypeI64 || insertStmt.Value[0].I64 != 1 {
		t.Errorf("first value = %+v, want int64 1", insertStmt.Value[0])
	}
	if insertStmt.Value[1].Type != cells.TypeStr || !bytes.Equal(insertStmt.Value[1].Str, []byte("Ada")) {
		t.Errorf("second value = %+v, want string Ada", insertStmt.Value[1])
	}
}

func TestParseUpdateStatement(t *testing.T) {
	stmt := parseStatement(t, "UPDATE users SET name = 'Grace' WHERE id = 1")

	updateStmt, ok := stmt.(*StmtUpdate)
	if !ok {
		t.Fatalf("statement type = %T, want *StmtUpdate", stmt)
	}
	if updateStmt.Table != "users" {
		t.Errorf("Table = %q, want users", updateStmt.Table)
	}
	if len(updateStmt.Value) != 1 || updateStmt.Value[0].Column != "name" {
		t.Errorf("Value = %+v, want name assignment", updateStmt.Value)
	}
	value, ok := updateStmt.Value[0].Expr.(*cells.Cell)
	if !ok || !bytes.Equal(value.Str, []byte("Grace")) {
		t.Errorf("updated value = %#v, want string Grace", updateStmt.Value[0].Expr)
	}
	condition, ok := updateStmt.Cond.(*ExprBinOp)
	if !ok || condition.Op != db.OP_EQ || condition.Left != "id" {
		t.Errorf("Cond = %#v, want id = 1", updateStmt.Cond)
	}
	value, ok = condition.Right.(*cells.Cell)
	if !ok || value.I64 != 1 {
		t.Errorf("condition value = %#v, want 1", condition.Right)
	}
}

func TestParseDeleteStatement(t *testing.T) {
	stmt := parseStatement(t, "DELETE FROM users WHERE id = 1")

	deleteStmt, ok := stmt.(*StmtDelete)
	if !ok {
		t.Fatalf("statement type = %T, want *StmtDelete", stmt)
	}
	if deleteStmt.Table != "users" {
		t.Errorf("Table = %q, want users", deleteStmt.Table)
	}
	condition, ok := deleteStmt.Cond.(*ExprBinOp)
	if !ok || condition.Op != db.OP_EQ || condition.Left != "id" {
		t.Errorf("Cond = %#v, want id = 1", deleteStmt.Cond)
	}
	value, ok := condition.Right.(*cells.Cell)
	if !ok || value.I64 != 1 {
		t.Errorf("condition value = %#v, want 1", condition.Right)
	}
}

func TestParseGroupedExpressionIsNotTuple(t *testing.T) {
	stmt := parseStatement(t, "SELECT (id + 1) FROM users WHERE id = 1")

	if _, ok := stmt.(*StmtSelect).Cols[0].(*ExprBinOp); !ok {
		t.Fatalf("grouped expression type = %T, want *ExprBinOp", stmt.(*StmtSelect).Cols[0])
	}
}

func TestParseTupleExpression(t *testing.T) {
	stmt := parseStatement(t, "SELECT (id + 1, name) FROM users WHERE id = 1")

	tuple, ok := stmt.(*StmtSelect).Cols[0].(*ExprTuple)
	if !ok {
		t.Fatalf("tuple expression type = %T, want *ExprTuple", stmt.(*StmtSelect).Cols[0])
	}
	if len(tuple.Kids) != 2 {
		t.Fatalf("tuple kids = %d, want 2", len(tuple.Kids))
	}
	if _, ok := tuple.Kids[0].(*ExprBinOp); !ok {
		t.Errorf("first tuple kid type = %T, want *ExprBinOp", tuple.Kids[0])
	}
	if tuple.Kids[1] != "name" {
		t.Errorf("second tuple kid = %#v, want name", tuple.Kids[1])
	}
}

func TestParseTupleComparison(t *testing.T) {
	stmt := parseStatement(t, "SELECT id FROM users WHERE (id, tenant) > (1, 'acme')")

	comparison, ok := stmt.(*StmtSelect).Cond.(*ExprBinOp)
	if !ok {
		t.Fatalf("condition type = %T, want *ExprBinOp", stmt.(*StmtSelect).Cond)
	}
	if comparison.Op != db.OP_GT {
		t.Fatalf("condition op = %v, want OP_GT", comparison.Op)
	}
	left, ok := comparison.Left.(*ExprTuple)
	if !ok || len(left.Kids) != 2 {
		t.Fatalf("left tuple = %#v, want two items", comparison.Left)
	}
	right, ok := comparison.Right.(*ExprTuple)
	if !ok || len(right.Kids) != 2 {
		t.Fatalf("right tuple = %#v, want two items", comparison.Right)
	}
}

func TestParseSelectStar(t *testing.T) {
	stmt := parseStatement(t, "SELECT * FROM users")

	selectStmt, ok := stmt.(*StmtSelect)
	if !ok {
		t.Fatalf("statement type = %T, want *StmtSelect", stmt)
	}
	if selectStmt.Table != "users" {
		t.Errorf("Table = %q, want users", selectStmt.Table)
	}
	if len(selectStmt.Cols) != 1 || selectStmt.Cols[0] != "*" {
		t.Errorf("Cols = %v, want [*]", selectStmt.Cols)
	}
	if selectStmt.Cond != nil {
		t.Errorf("Cond = %#v, want nil", selectStmt.Cond)
	}
}

func parseStatement(t *testing.T, input string) interface{} {
	t.Helper()

	parser := NewParser(input)
	stmt, err := parser.parseStmt()
	if err != nil {
		t.Fatalf("parseStmt(%q) returned error: %v", input, err)
	}
	return stmt
}
