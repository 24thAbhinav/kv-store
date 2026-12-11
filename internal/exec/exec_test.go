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

func equality(column string, value cells.Cell) interface{} {
	return &parser.ExprBinOp{Op: db.OP_EQ, Left: column, Right: &value}
}

func TestExecSelectWithoutWhereScansTable(t *testing.T) {
	d := newDB(t)
	createRangeTable(t, d)

	result, err := ExecStmt(d, &parser.StmtSelect{
		Table: "users",
		Cols:  []interface{}{"id"},
	})
	if err != nil {
		t.Fatalf("SELECT without WHERE returned error: %v", err)
	}
	if got := collectIDs(t, result); !reflect.DeepEqual(got, []int64{1, 2, 3, 4, 5}) {
		t.Fatalf("ids = %v, want [1 2 3 4 5]", got)
	}
}

func TestExecSelectStarExpandsSchemaColumns(t *testing.T) {
	d := newDB(t)
	createRangeTable(t, d)

	result, err := ExecStmt(d, &parser.StmtSelect{
		Table: "users",
		Cols:  []interface{}{"*"},
		Cond:  comparison("id", db.OP_EQ, 3),
	})
	if err != nil {
		t.Fatalf("SELECT * returned error: %v", err)
	}
	if !reflect.DeepEqual(result.Header, []string{"id", "age", "name"}) {
		t.Fatalf("Header = %v, want [id age name]", result.Header)
	}
	if len(result.Values) != 1 || len(result.Values[0]) != 3 {
		t.Fatalf("Values = %+v, want one row with three cells", result.Values)
	}
	if result.Values[0][0].I64 != 3 || result.Values[0][1].I64 != 30 || string(result.Values[0][2].Str) != "user" {
		t.Fatalf("row = %+v, want [3 30 user]", result.Values[0])
	}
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

	key := equality("id", cells.Cell{Type: cells.TypeI64, I64: 7})
	result, err = ExecStmt(d, &parser.StmtSelect{
		Table: "users",
		Cols:  []interface{}{"name"},
		Cond:  key,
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
		Cond:  key,
		Value: []parser.ExprAssign{{Column: "name", Expr: &cells.Cell{Type: cells.TypeStr, Str: []byte("Grace")}}},
	})
	if err != nil {
		t.Fatalf("UPDATE returned error: %v", err)
	}
	if result.Updated != 1 {
		t.Fatalf("UPDATE Updated = %d, want 1", result.Updated)
	}

	result, err = ExecStmt(d, &parser.StmtSelect{Table: "users", Cols: []interface{}{"name"}, Cond: key})
	if err != nil {
		t.Fatalf("SELECT after UPDATE returned error: %v", err)
	}
	if got := string(result.Values[0][0].Str); got != "Grace" {
		t.Fatalf("updated name = %q, want Grace", got)
	}

	result, err = ExecStmt(d, &parser.StmtDelete{Table: "users", Cond: key})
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
	if _, err := ExecStmt(d, &parser.StmtInsert{
		Table: "users",
		Value: []cells.Cell{
			{Type: cells.TypeI64, I64: 7},
			{Type: cells.TypeStr, Str: []byte("Ada")},
		},
	}); err != nil {
		t.Fatalf("INSERT returned error: %v", err)
	}

	if _, err := ExecStmt(d, &parser.StmtInsert{Table: "users", Value: []cells.Cell{{Type: cells.TypeI64, I64: 7}}}); err == nil {
		t.Fatal("INSERT returned nil error for invalid value count")
	}
	if _, err := ExecStmt(d, &parser.StmtSelect{
		Table: "users",
		Cols:  []interface{}{"missing"},
		Cond:  equality("id", cells.Cell{Type: cells.TypeI64, I64: 7}),
	}); err == nil {
		t.Fatal("SELECT returned nil error for missing column")
	}
	if _, err := ExecStmt(d, &parser.StmtSelect{
		Table: "users",
		Cols:  []interface{}{"id"},
		Cond:  equality("name", cells.Cell{Type: cells.TypeStr, Str: []byte("Ada")}),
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
	missingKey := equality("id", cells.Cell{Type: cells.TypeI64, I64: 8})
	if result, err := ExecStmt(d, &parser.StmtUpdate{Table: "users", Cond: missingKey}); err != nil || result.Updated != 0 {
		t.Fatalf("missing UPDATE = %+v, error %v; want Updated=0", result, err)
	}
	if result, err := ExecStmt(d, &parser.StmtDelete{Table: "users", Cond: missingKey}); err != nil || result.Updated != 0 {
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
		Cond:  equality("id", cells.Cell{Type: cells.TypeI64, I64: 7}),
		Value: []parser.ExprAssign{{Column: "id", Expr: &cells.Cell{Type: cells.TypeI64, I64: 8}}},
	})
	if err == nil {
		t.Fatal("UPDATE primary key returned nil error")
	}
}

func createRangeTable(t *testing.T, d *db.DB) {
	t.Helper()
	if _, err := ExecStmt(d, &parser.StmtCreateTable{
		Table: "users",
		Cols: []cells.Column{
			{Name: "id", Type: cells.TypeI64},
			{Name: "age", Type: cells.TypeI64},
			{Name: "name", Type: cells.TypeStr},
		},
		Pkey: []string{"id"},
	}); err != nil {
		t.Fatalf("CREATE TABLE returned error: %v", err)
	}
	for id := int64(1); id <= 5; id++ {
		if _, err := ExecStmt(d, &parser.StmtInsert{
			Table: "users",
			Value: []cells.Cell{
				{Type: cells.TypeI64, I64: id},
				{Type: cells.TypeI64, I64: id * 10},
				{Type: cells.TypeStr, Str: []byte("user")},
			},
		}); err != nil {
			t.Fatalf("INSERT %d returned error: %v", id, err)
		}
	}
}

func comparison(column string, op db.ExprOp, value int64) interface{} {
	return &parser.ExprBinOp{
		Op:    op,
		Left:  column,
		Right: &cells.Cell{Type: cells.TypeI64, I64: value},
	}
}

func collectIDs(t *testing.T, result SQLResult) []int64 {
	t.Helper()
	ids := make([]int64, len(result.Values))
	for i, row := range result.Values {
		if len(row) != 1 || row[0].Type != cells.TypeI64 {
			t.Fatalf("result row = %+v, want one int64 cell", row)
		}
		ids[i] = row[0].I64
	}
	return ids
}

func TestExecSelectPrimaryKeyRanges(t *testing.T) {
	d := newDB(t)
	createRangeTable(t, d)

	tests := []struct {
		name string
		cond interface{}
		want []int64
	}{
		{name: "greater", cond: comparison("id", db.OP_GT, 3), want: []int64{4, 5}},
		{name: "greater or equal", cond: comparison("id", db.OP_GE, 3), want: []int64{3, 4, 5}},
		{name: "less", cond: comparison("id", db.OP_LT, 3), want: []int64{1, 2}},
		{name: "less or equal", cond: comparison("id", db.OP_LE, 3), want: []int64{1, 2, 3}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := ExecStmt(d, &parser.StmtSelect{
				Table: "users",
				Cols:  []interface{}{"id"},
				Cond:  tt.cond,
			})
			if err != nil {
				t.Fatalf("SELECT returned error: %v", err)
			}
			if got := collectIDs(t, result); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("ids = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestExecSelectBoundedRange(t *testing.T) {
	d := newDB(t)
	createRangeTable(t, d)
	cond := &parser.ExprBinOp{
		Op:    db.OP_AND,
		Left:  comparison("id", db.OP_GT, 1),
		Right: comparison("id", db.OP_LT, 5),
	}

	result, err := ExecStmt(d, &parser.StmtSelect{
		Table: "users",
		Cols:  []interface{}{"id"},
		Cond:  cond,
	})
	if err != nil {
		t.Fatalf("SELECT returned error: %v", err)
	}
	if got := collectIDs(t, result); !reflect.DeepEqual(got, []int64{2, 3, 4}) {
		t.Fatalf("ids = %v, want [2 3 4]", got)
	}
}

func TestExecUpdateAndDeleteMultipleRows(t *testing.T) {
	d := newDB(t)
	createRangeTable(t, d)

	updated, err := ExecStmt(d, &parser.StmtUpdate{
		Table: "users",
		Cond:  comparison("id", db.OP_GE, 3),
		Value: []parser.ExprAssign{{Column: "name", Expr: &cells.Cell{Type: cells.TypeStr, Str: []byte("updated")}}},
	})
	if err != nil {
		t.Fatalf("UPDATE returned error: %v", err)
	}
	if updated.Updated != 3 {
		t.Fatalf("UPDATE count = %d, want 3", updated.Updated)
	}

	deleted, err := ExecStmt(d, &parser.StmtDelete{
		Table: "users",
		Cond:  comparison("id", db.OP_LT, 3),
	})
	if err != nil {
		t.Fatalf("DELETE returned error: %v", err)
	}
	if deleted.Updated != 2 {
		t.Fatalf("DELETE count = %d, want 2", deleted.Updated)
	}
}

func TestExecRejectsUnsupportedWhere(t *testing.T) {
	d := newDB(t)
	createRangeTable(t, d)
	cond := &parser.ExprBinOp{
		Op:    db.OP_OR,
		Left:  comparison("id", db.OP_EQ, 1),
		Right: comparison("id", db.OP_EQ, 5),
	}

	if _, err := ExecStmt(d, &parser.StmtSelect{
		Table: "users",
		Cols:  []interface{}{"id"},
		Cond:  cond,
	}); err == nil {
		t.Fatal("SELECT returned nil error for unsupported OR range")
	}

	if _, err := ExecStmt(d, &parser.StmtSelect{
		Table: "users",
		Cols:  []interface{}{"id"},
		Cond:  comparison("age", db.OP_GT, 20),
	}); err == nil {
		t.Fatal("SELECT returned nil error for non-primary-key range")
	}
}

func createCompositeTable(t *testing.T, d *db.DB) {
	t.Helper()
	if _, err := ExecStmt(d, &parser.StmtCreateTable{
		Table: "events",
		Cols: []cells.Column{
			{Name: "bucket", Type: cells.TypeI64},
			{Name: "seq", Type: cells.TypeI64},
			{Name: "name", Type: cells.TypeStr},
		},
		Pkey: []string{"bucket", "seq"},
	}); err != nil {
		t.Fatalf("CREATE TABLE returned error: %v", err)
	}
	for _, values := range [][2]int64{{1, 0}, {1, 1}, {2, 0}, {2, 1}} {
		if _, err := ExecStmt(d, &parser.StmtInsert{
			Table: "events",
			Value: []cells.Cell{
				{Type: cells.TypeI64, I64: values[0]},
				{Type: cells.TypeI64, I64: values[1]},
				{Type: cells.TypeStr, Str: []byte("event")},
			},
		}); err != nil {
			t.Fatalf("INSERT %v returned error: %v", values, err)
		}
	}
}

func tuple(items ...interface{}) *parser.ExprTuple {
	return &parser.ExprTuple{Kids: items}
}

func TestExecCompositePrimaryKeyEquality(t *testing.T) {
	d := newDB(t)
	createCompositeTable(t, d)
	cond := &parser.ExprBinOp{
		Op: db.OP_AND,
		Left: equality("bucket", cells.Cell{
			Type: cells.TypeI64,
			I64:  1,
		}),
		Right: equality("seq", cells.Cell{
			Type: cells.TypeI64,
			I64:  1,
		}),
	}

	result, err := ExecStmt(d, &parser.StmtSelect{
		Table: "events",
		Cols:  []interface{}{"bucket", "seq"},
		Cond:  cond,
	})
	if err != nil {
		t.Fatalf("SELECT returned error: %v", err)
	}
	if len(result.Values) != 1 || result.Values[0][0].I64 != 1 || result.Values[0][1].I64 != 1 {
		t.Fatalf("result = %+v, want (1,1)", result.Values)
	}
}

func TestExecCompositeTupleRange(t *testing.T) {
	d := newDB(t)
	createCompositeTable(t, d)
	cond := &parser.ExprBinOp{
		Op:   db.OP_GT,
		Left: tuple("bucket", "seq"),
		Right: tuple(
			&cells.Cell{Type: cells.TypeI64, I64: 1},
			&cells.Cell{Type: cells.TypeI64, I64: 0},
		),
	}

	result, err := ExecStmt(d, &parser.StmtSelect{
		Table: "events",
		Cols:  []interface{}{"bucket", "seq"},
		Cond:  cond,
	})
	if err != nil {
		t.Fatalf("SELECT returned error: %v", err)
	}
	want := [][2]int64{{1, 1}, {2, 0}, {2, 1}}
	if len(result.Values) != len(want) {
		t.Fatalf("result rows = %d, want %d", len(result.Values), len(want))
	}
	for i, row := range result.Values {
		if row[0].I64 != want[i][0] || row[1].I64 != want[i][1] {
			t.Errorf("row %d = %+v, want %v", i, row, want[i])
		}
	}
}
