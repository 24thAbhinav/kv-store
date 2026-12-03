package parser

import (
	"bytes"
	"testing"

	"kvstore/internal/cells"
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
	if len(selectStmt.Keys) != 1 || selectStmt.Keys[0].Column != "id" || selectStmt.Keys[0].Value.I64 != 1 {
		t.Errorf("Keys = %+v, want id = 1", selectStmt.Keys)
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
	if !bytes.Equal(updateStmt.Value[0].Value.Str, []byte("Grace")) {
		t.Errorf("updated value = %q, want Grace", updateStmt.Value[0].Value.Str)
	}
	if len(updateStmt.Keys) != 1 || updateStmt.Keys[0].Column != "id" || updateStmt.Keys[0].Value.I64 != 1 {
		t.Errorf("Keys = %+v, want id = 1", updateStmt.Keys)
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
	if len(deleteStmt.Keys) != 1 || deleteStmt.Keys[0].Column != "id" || deleteStmt.Keys[0].Value.I64 != 1 {
		t.Errorf("Keys = %+v, want id = 1", deleteStmt.Keys)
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
