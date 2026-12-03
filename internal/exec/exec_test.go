package exec

import (
	"testing"

	"kvstore/internal/cells"
	"kvstore/internal/db"
	"kvstore/internal/parser"
)

func newDB(t *testing.T) *db.DB {
	t.Helper()

	t.Chdir(t.TempDir())
	d := &db.DB{}
	if err := d.Open(); err != nil {
		t.Fatalf("Open() returned error: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func TestExecStmtCRUD(t *testing.T) {
	d := newDB(t)

	if _, err := ExecStmt(d, &parser.StmtCreateTable{
		Table: "users",
		Cols: []cells.Column{
			{Name: "id", Type: cells.TypeI64},
			{Name: "name", Type: cells.TypeStr},
		},
		Pkey: []string{"id"},
	}); err != nil {
		t.Fatalf("CREATE TABLE returned error: %v", err)
	}

	result, err := ExecStmt(d, &parser.StmtInsert{
		Table: "users",
		Value: []cells.Cell{
			{Type: cells.TypeI64, I64: 7},
			{Type: cells.TypeStr, Str: []byte("Ada")},
		},
	})
	if err != nil {
		t.Fatalf("INSERT returned error: %v", err)
	}
	if result.Updated != 1 {
		t.Fatalf("INSERT Updated = %d, want 1", result.Updated)
	}

	key := []parser.NamedCell{{Column: "id", Value: cells.Cell{Type: cells.TypeI64, I64: 7}}}
	result, err = ExecStmt(d, &parser.StmtSelect{
		Table: "users",
		Cols:  []string{"name"},
		Keys:  key,
	})
	if err != nil {
		t.Fatalf("SELECT returned error: %v", err)
	}
	if len(result.Values) != 1 || len(result.Values[0]) != 1 || string(result.Values[0][0].Str) != "Ada" {
		t.Fatalf("SELECT Values = %+v, want one row containing Ada", result.Values)
	}

	result, err = ExecStmt(d, &parser.StmtUpdate{
		Table: "users",
		Keys:  key,
		Value: []parser.NamedCell{{Column: "name", Value: cells.Cell{Type: cells.TypeStr, Str: []byte("Grace")}}},
	})
	if err != nil {
		t.Fatalf("UPDATE returned error: %v", err)
	}
	if result.Updated != 1 {
		t.Fatalf("UPDATE Updated = %d, want 1", result.Updated)
	}

	result, err = ExecStmt(d, &parser.StmtDelete{Table: "users", Keys: key})
	if err != nil {
		t.Fatalf("DELETE returned error: %v", err)
	}
	if result.Updated != 1 {
		t.Fatalf("DELETE Updated = %d, want 1", result.Updated)
	}
}

func TestExecStmtRejectsPrimaryKeyUpdate(t *testing.T) {
	d := newDB(t)
	if _, err := ExecStmt(d, &parser.StmtCreateTable{
		Table: "users",
		Cols: []cells.Column{
			{Name: "id", Type: cells.TypeI64},
			{Name: "name", Type: cells.TypeStr},
		},
		Pkey: []string{"id"},
	}); err != nil {
		t.Fatalf("CREATE TABLE returned error: %v", err)
	}

	_, err := ExecStmt(d, &parser.StmtUpdate{
		Table: "users",
		Keys:  []parser.NamedCell{{Column: "id", Value: cells.Cell{Type: cells.TypeI64, I64: 7}}},
		Value: []parser.NamedCell{{Column: "id", Value: cells.Cell{Type: cells.TypeI64, I64: 8}}},
	})
	if err == nil {
		t.Fatal("UPDATE primary key returned nil error")
	}
}
