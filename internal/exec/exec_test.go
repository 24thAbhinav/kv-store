package exec

import (
	"reflect"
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
	d.Tables = nil
	if _, err := d.GetSchema("users"); err != nil {
		t.Fatalf("GetSchema after cache clear returned error: %v", err)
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
	if !reflect.DeepEqual(result.Header, []string{"name"}) {
		t.Fatalf("SELECT Header = %v, want [name]", result.Header)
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

	result, err = ExecStmt(d, &parser.StmtSelect{Table: "users", Cols: []string{"name"}, Keys: key})
	if err != nil {
		t.Fatalf("SELECT after UPDATE returned error: %v", err)
	}
	if got := string(result.Values[0][0].Str); got != "Grace" {
		t.Fatalf("updated name = %q, want Grace", got)
	}

	result, err = ExecStmt(d, &parser.StmtDelete{Table: "users", Keys: key})
	if err != nil {
		t.Fatalf("DELETE returned error: %v", err)
	}
	if result.Updated != 1 {
		t.Fatalf("DELETE Updated = %d, want 1", result.Updated)
	}
}

func TestExecHelpers(t *testing.T) {
	columns := []cells.Column{{Name: "id"}, {Name: "name"}}
	indices, err := lookupColumns(columns, []string{"name", "id"})
	if err != nil {
		t.Fatalf("lookupColumns returned error: %v", err)
	}
	if !reflect.DeepEqual(indices, []int{1, 0}) {
		t.Fatalf("lookupColumns = %v, want [1 0]", indices)
	}
	if _, err := lookupColumns(columns, []string{"missing"}); err == nil {
		t.Fatal("lookupColumns returned nil error for missing column")
	}

	schema := &cells.Schema{Cols: columns, PKey: []int{0}}
	row, err := makePKey(schema, []parser.NamedCell{{Column: "id", Value: cells.Cell{Type: cells.TypeI64, I64: 7}}})
	if err != nil {
		t.Fatalf("makePKey returned error: %v", err)
	}
	if row[0].I64 != 7 || row[1].Type != 0 {
		t.Fatalf("makePKey = %+v, want id=7 and empty name", row)
	}
	if _, err := makePKey(schema, nil); err == nil {
		t.Fatal("makePKey returned nil error for missing primary key")
	}
	if _, err := makePKey(schema, []parser.NamedCell{{Column: "name"}}); err == nil {
		t.Fatal("makePKey returned nil error for non-primary-key condition")
	}

	full := cells.Row{{Type: cells.TypeI64, I64: 7}, {Type: cells.TypeStr, Str: []byte("Ada")}}
	subset := subsetRow(full, []int{1})
	if len(subset) != 1 || string(subset[0].Str) != "Ada" {
		t.Fatalf("subsetRow = %+v, want [Ada]", subset)
	}
}

func TestExecStmtInvalidOperations(t *testing.T) {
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

	if _, err := ExecStmt(d, &parser.StmtInsert{Table: "users", Value: []cells.Cell{{Type: cells.TypeI64, I64: 7}}}); err == nil {
		t.Fatal("INSERT returned nil error for invalid value count")
	}
	if _, err := ExecStmt(d, &parser.StmtSelect{
		Table: "users",
		Cols:  []string{"missing"},
		Keys:  []parser.NamedCell{{Column: "id", Value: cells.Cell{Type: cells.TypeI64, I64: 7}}},
	}); err == nil {
		t.Fatal("SELECT returned nil error for missing column")
	}
	if _, err := ExecStmt(d, &parser.StmtSelect{
		Table: "users",
		Cols:  []string{"id"},
		Keys:  []parser.NamedCell{{Column: "name", Value: cells.Cell{Type: cells.TypeStr, Str: []byte("Ada")}}},
	}); err == nil {
		t.Fatal("SELECT returned nil error for non-primary-key WHERE condition")
	}
}

func TestExecStmtAffectedRowCounts(t *testing.T) {
	d := newDB(t)
	if _, err := ExecStmt(d, &parser.StmtCreateTable{
		Table: "users",
		Cols:  []cells.Column{{Name: "id", Type: cells.TypeI64}},
		Pkey:  []string{"id"},
	}); err != nil {
		t.Fatalf("CREATE TABLE returned error: %v", err)
	}
	insert := &parser.StmtInsert{Table: "users", Value: []cells.Cell{{Type: cells.TypeI64, I64: 7}}}
	if result, err := ExecStmt(d, insert); err != nil || result.Updated != 1 {
		t.Fatalf("first INSERT = %+v, error %v; want Updated=1", result, err)
	}
	if result, err := ExecStmt(d, insert); err != nil || result.Updated != 0 {
		t.Fatalf("duplicate INSERT = %+v, error %v; want Updated=0", result, err)
	}
	missingKey := []parser.NamedCell{{Column: "id", Value: cells.Cell{Type: cells.TypeI64, I64: 8}}}
	if result, err := ExecStmt(d, &parser.StmtUpdate{Table: "users", Keys: missingKey}); err != nil || result.Updated != 0 {
		t.Fatalf("missing UPDATE = %+v, error %v; want Updated=0", result, err)
	}
	if result, err := ExecStmt(d, &parser.StmtDelete{Table: "users", Keys: missingKey}); err != nil || result.Updated != 0 {
		t.Fatalf("missing DELETE = %+v, error %v; want Updated=0", result, err)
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
