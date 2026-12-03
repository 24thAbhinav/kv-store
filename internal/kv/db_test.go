package kv

import (
	"bytes"
	"testing"

	"kvstore/internal/cells"
	"kvstore/internal/parser"
)

func newDB(t *testing.T) *DB {
	t.Helper()

	t.Chdir(t.TempDir())
	db := &DB{}
	if err := db.Open(); err != nil {
		t.Fatalf("Open() returned error: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func testSchema() *cells.Schema {
	return &cells.Schema{
		Table: "users",
		Cols: []cells.Column{
			{Name: "id", Type: cells.TypeI64},
			{Name: "tenant", Type: cells.TypeStr},
			{Name: "name", Type: cells.TypeStr},
		},
		PKey: []int{0},
	}
}

func TestDBCRUD(t *testing.T) {
	db := newDB(t)
	schema := testSchema()
	row := cells.Row{
		{Type: cells.TypeI64, I64: 7},
		{Type: cells.TypeStr, Str: []byte("acme")},
		{Type: cells.TypeStr, Str: []byte("Ada")},
	}

	updated, err := db.Insert(schema, row)
	if err != nil {
		t.Fatalf("Insert() returned error: %v", err)
	}
	if updated {
		t.Error("Insert() updated = true, want false")
	}

	updated, err = db.Insert(schema, row)
	if err != nil {
		t.Fatalf("duplicate Insert() returned error: %v", err)
	}
	if updated {
		t.Error("duplicate Insert() updated = true, want false")
	}

	selected := schema.NewRow()
	selected[0] = row[0]
	ok, err := db.Select(schema, selected)
	if err != nil {
		t.Fatalf("Select() returned error: %v", err)
	}
	if !ok {
		t.Fatal("Select() ok = false, want true")
	}
	if !bytes.Equal(selected[1].Str, row[1].Str) || !bytes.Equal(selected[2].Str, row[2].Str) {
		t.Errorf("selected row = %+v, want %+v", selected, row)
	}

	row[2].Str = []byte("Grace")
	updated, err = db.Update(schema, row)
	if err != nil {
		t.Fatalf("Update() returned error: %v", err)
	}
	if !updated {
		t.Error("Update() updated = false, want true")
	}

	updated, err = db.Upsert(schema, cells.Row{
		{Type: cells.TypeI64, I64: 8},
		{Type: cells.TypeStr, Str: []byte("acme")},
		{Type: cells.TypeStr, Str: []byte("Lin")},
	})
	if err != nil {
		t.Fatalf("Upsert() returned error: %v", err)
	}
	if updated {
		t.Error("Upsert() new row updated = true, want false")
	}

	deleted, err := db.Delete(schema, row)
	if err != nil {
		t.Fatalf("Delete() returned error: %v", err)
	}
	if !deleted {
		t.Error("Delete() deleted = false, want true")
	}

	missing := schema.NewRow()
	missing[0] = row[0]
	ok, err = db.Select(schema, missing)
	if err != nil {
		t.Fatalf("Select() missing row returned error: %v", err)
	}
	if ok {
		t.Error("Select() missing row ok = true, want false")
	}
}

func TestDBRejectsInvalidRows(t *testing.T) {
	db := newDB(t)
	schema := testSchema()
	row := cells.Row{}

	if _, err := db.Insert(schema, row); err == nil {
		t.Error("Insert() returned nil error for invalid row")
	}
	if _, err := db.Upsert(schema, row); err == nil {
		t.Error("Upsert() returned nil error for invalid row")
	}
	if _, err := db.Update(schema, row); err == nil {
		t.Error("Update() returned nil error for invalid row")
	}
	if _, err := db.Select(schema, row); err == nil {
		t.Error("Select() returned nil error for invalid row")
	}
	if _, err := db.Delete(schema, row); err == nil {
		t.Error("Delete() returned nil error for invalid row")
	}
}

func TestExecStmtCRUD(t *testing.T) {
	db := newDB(t)

	if _, err := db.ExecStmt(&parser.StmtCreateTable{
		Table: "users",
		Cols: []cells.Column{
			{Name: "id", Type: cells.TypeI64},
			{Name: "name", Type: cells.TypeStr},
		},
		Pkey: []string{"id"},
	}); err != nil {
		t.Fatalf("CREATE TABLE returned error: %v", err)
	}

	result, err := db.ExecStmt(&parser.StmtInsert{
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
	result, err = db.ExecStmt(&parser.StmtSelect{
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

	result, err = db.ExecStmt(&parser.StmtUpdate{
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

	result, err = db.ExecStmt(&parser.StmtDelete{Table: "users", Keys: key})
	if err != nil {
		t.Fatalf("DELETE returned error: %v", err)
	}
	if result.Updated != 1 {
		t.Fatalf("DELETE Updated = %d, want 1", result.Updated)
	}
}

func TestExecStmtRejectsPrimaryKeyUpdate(t *testing.T) {
	db := newDB(t)
	if _, err := db.ExecStmt(&parser.StmtCreateTable{
		Table: "users",
		Cols: []cells.Column{
			{Name: "id", Type: cells.TypeI64},
			{Name: "name", Type: cells.TypeStr},
		},
		Pkey: []string{"id"},
	}); err != nil {
		t.Fatalf("CREATE TABLE returned error: %v", err)
	}

	_, err := db.ExecStmt(&parser.StmtUpdate{
		Table: "users",
		Keys:  []parser.NamedCell{{Column: "id", Value: cells.Cell{Type: cells.TypeI64, I64: 7}}},
		Value: []parser.NamedCell{{Column: "id", Value: cells.Cell{Type: cells.TypeI64, I64: 8}}},
	})
	if err == nil {
		t.Fatal("UPDATE primary key returned nil error")
	}
}
