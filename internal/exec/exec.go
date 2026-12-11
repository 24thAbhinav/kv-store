package exec

import (
	"encoding/json"
	"errors"
	"fmt"
	"kvstore/internal/cells"
	"kvstore/internal/db"
	"kvstore/internal/kv"
	"kvstore/internal/parser"
)

type SQLResult struct {
	Updated int
	Header  []string
	Values  []cells.Row
}

//SELECT id, name FROM users WHERE id = 1;

//	SQLResult{
//	    Header: []string{"id", "name"},
//	    Values: []Row{
//	        {
//	            {Type: cells.TypeI64, I64: 1},
//	            {Type: cells.TypeStr, Str: []byte("Ada")},
//	        },
//	    },
//	}

//UPDATE users SET name = 'Bob' WHERE id = 1;

//	SQLResult{
//	  Updated: 1,
//	}

// since the CRUD func above dont understand the Abstract syntax parsed from the sql we need this

// SQL query
//
//	↓
//
// Parser: converts SQL into an AST (StmtSelect, StmtInsert, etc.)
//
//	↓
//
// ExecStmt: identifies the AST type and dispatches it
//
//	↓
//
// execXXX: converts AST data into schema-compatible rows and performs  the actual operation using the KV store
// INPUT:  &StmtSelect{Table: "t", Cols: ["*"], Cond: nil}
//
// OUTPUT: SQLResult{
//
//	    Header: ["id", "name"],
//	    Values: []cells.Row{
//	        {{TypeI64, I64: 1}, {TypeStr, Str: "alice"}},
//	        {{TypeI64, I64: 2}, {TypeStr, Str: "bob"}},
//	    },
//	}
func ExecStmt(d *db.DB, stmt interface{}) (r SQLResult, err error) {
	switch ptr := stmt.(type) {
	case *parser.StmtCreateTable:
		err = execCreateTable(d, ptr)

	case *parser.StmtSelect:
		schema, schemaErr := d.GetSchema(ptr.Table)
		if schemaErr != nil {
			err = schemaErr
			break
		}
		r.Header = makeHeaders(&schema, ptr.Cols)
		r.Values, err = execSelect(d, ptr, &schema)

	case *parser.StmtInsert:
		r.Updated, err = execInsert(d, ptr)

	case *parser.StmtUpdate:
		r.Updated, err = execUpdate(d, ptr)

	case *parser.StmtDelete:
		r.Updated, err = execDelete(d, ptr)

	default:
		panic("unreachable")
	}

	return
}

// INPUT:  schema{Cols: [id, name]}, cols: ["*"]
// OUTPUT: ["id", "name"]
//
// INPUT:  schema{Cols: [id, age, name]}, cols: ["id", ExprBinOp(age + 5)]
// OUTPUT: ["id", "column2"]
func makeHeaders(schema *cells.Schema, cols []interface{}) []string {
	headers := make([]string, 0, len(cols))

	for _, col := range cols {
		if col == "*" {
			for _, column := range schema.Cols {
				headers = append(headers, column.Name)
			}
		} else if name, ok := col.(string); ok {
			headers = append(headers, name)
		} else {
			headers = append(headers, fmt.Sprintf("column%d", len(headers)+1))
		}
	}

	return headers
}

// type Schema struct {
// 	Table string
// 	Cols  []Column
// 	PKey  []int
// }

// AST representation
// StmtCreatTable{
//     table: "users",
//     cols: []cells.Column{
//         {Name: "id", Type: cells.TypeI64},
//         {Name: "name", Type: cells.TypeStr},
//     },
//     pkey: []string{"id"},
// }

// Database representation
// cells.Schema{
//     Table: "users",
//     Cols: []cells.Column{
//         {Name: "id", Type: cells.TypeI64},
//         {Name: "name", Type: cells.TypeStr},
//     },
//     PKey: []int{0},
// }

// INPUT:  &StmtCreateTable{Table: "t", Cols: [{id, I64}, {name, Str}], Pkey: ["id"]}
//
// OUTPUT: nil; schema {Table: "t", Cols: [...], PKey: [0]} stored as JSON
// under the key "@schema_t"
func execCreateTable(d *db.DB, stmt *parser.StmtCreateTable) (err error) {
	pkeyIndex, err := lookupColumns(stmt.Cols, stmt.Pkey)
	if err != nil {
		return err
	}

	schema := cells.Schema{
		Table: stmt.Table,
		Cols:  stmt.Cols,
		PKey:  pkeyIndex,
	}

	jsonEncoding, err := json.Marshal(schema)

	if err != nil {
		return err
	}

	key := []byte("@schema_" + stmt.Table)

	_, err = d.KV.SetEx(key, jsonEncoding, kv.ModeInsert)

	if err != nil {
		return err
	}

	if d.Tables == nil {
		d.Tables = make(map[string]cells.Schema)
	}
	d.Tables[stmt.Table] = schema

	return nil
}

// lookupColumns maps column names to their schema indexes.
// Example: [id, name] + [name, id] -> [1, 0]
//
// INPUT:  columns: [id, name], names: [name, id]
// OUTPUT: [1, 0], nil
//
// INPUT:  columns: [id, name], names: [age]
// OUTPUT: nil, error `column "age" is not found`
func lookupColumns(columns []cells.Column, names []string) ([]int, error) {
	indices := make([]int, len(names))
	for nameIndex, name := range names {
		found := false
		for columnIndex, column := range columns {
			if column.Name == name {
				indices[nameIndex] = columnIndex
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("column %q is not found", name)
		}
	}
	return indices, nil
}

// INPUT:  schema{PKey: [0]}, index: 0
// OUTPUT: true
//
// INPUT:  schema{PKey: [0]}, index: 1
// OUTPUT: false
func isPrimaryKey(schema *cells.Schema, index int) bool {
	for _, pkeyIndex := range schema.PKey {
		if pkeyIndex == index {
			return true
		}
	}
	return false
}

// INPUT:  schema{PKey: [0]}, cond: ExprBinOp{OP_EQ, "id", 1}
// OUTPUT: row [{I64 1}, {zero}] (only primary-key cells are set)
//
// INPUT:  schema{PKey: [0]}, cond: ExprBinOp{OP_EQ, "name", "alice"}
// OUTPUT: nil, error `column "name" is not a primary key`
func matchPKey(schema *cells.Schema, cond interface{}) (cells.Row, error) {
	if keys, ok := MatchAllEq(cond, nil); ok {
		return makePKey(schema, keys)
	}

	return nil, errors.New("unimplemented WHERE")
}

// INPUT:  cond: id = 1 AND tenant = "acme"
//
// OUTPUT: []NamedCell{
//
//	    {Column: "id", Value: {I64 1}},
//	    {Column: "tenant", Value: {Str "acme"}},
//	}, true
//
// INPUT:  cond: age > 5
// OUTPUT: nil, false
func MatchAllEq(cond interface{}, out []parser.NamedCell) ([]parser.NamedCell, bool) {
	switch expr := cond.(type) {

	case *parser.ExprBinOp:
		switch expr.Op {

		case db.OP_AND:
			var ok bool

			// Extract conditions from the left side.
			out, ok = MatchAllEq(expr.Left, out)
			if !ok {
				return nil, false
			}

			// Extract conditions from the right side.
			return MatchAllEq(expr.Right, out)

		case db.OP_EQ:
			// Left side must be a column name.
			column, ok := expr.Left.(string)
			if !ok {
				return nil, false
			}

			// Right side must be a constant cell.
			value, ok := expr.Right.(*cells.Cell)
			if !ok {
				return nil, false
			}

			out = append(out, parser.NamedCell{
				Column: column,
				Value:  *value,
			})

			return out, true
		}
	}

	return nil, false
}

// makePKey builds a row from the primary-key conditions in WHERE.
// Example: WHERE id = 7 -> row with id set to 7
//
// INPUT:  schema{PKey: [0], Cols: [id, name]}, keys: [{Column: "id", Value: {I64 7}}]
// OUTPUT: row [{I64 7}, {zero}], nil
//
// INPUT:  schema{PKey: [0]}, keys: [{Column: "name", Value: {Str "ada"}}]
// OUTPUT: nil, error `column "name" is not a primary key`
func makePKey(schema *cells.Schema, keys []parser.NamedCell) (cells.Row, error) {
	if schema == nil {
		return nil, errors.New("nil schema")
	}

	row := schema.NewRow()
	seen := make(map[int]bool, len(schema.PKey))
	for _, index := range schema.PKey {
		if index < 0 || index >= len(schema.Cols) {
			return nil, errors.New("invalid primary key index")
		}
	}

	for _, key := range keys {
		indices, err := lookupColumns(schema.Cols, []string{key.Column})
		if err != nil {
			return nil, err
		}
		index := indices[0]
		if !isPrimaryKey(schema, index) {
			return nil, fmt.Errorf("column %q is not a primary key", key.Column)
		}
		if seen[index] {
			return nil, fmt.Errorf("primary key column %q appears more than once", key.Column)
		}
		seen[index] = true
		row[index] = key.Value
	}

	for _, index := range schema.PKey {
		if !seen[index] {
			return nil, fmt.Errorf("primary key column %q is required", schema.Cols[index].Name)
		}
	}

	return row, nil
}

// subsetRow returns only the cells at the requested indexes.
// Example: [id=7, name=Ada] + [1] -> [name=Ada]
//
// INPUT:  row [{I64 7}, {Str "Ada"}], indices: [1]
// OUTPUT: [{Str "Ada"}]
func subsetRow(row cells.Row, indices []int) cells.Row {
	subset := make(cells.Row, len(indices))
	for subsetIndex, rowIndex := range indices {
		subset[subsetIndex] = row[rowIndex]
	}
	return subset
}

// SELECT id, age + 5 FROM users WHERE id = 1;
//
// INPUT:  StmtSelect{Table: "t", Cols: ["*"], Cond: nil}, schema
//
// OUTPUT: []cells.Row{
//
//	    {{TypeI64, I64: 1}, {TypeStr, Str: "alice"}},
//	    {{TypeI64, I64: 2}, {TypeStr, Str: "bob"}},
//	}
func execSelect(d *db.DB, stmt *parser.StmtSelect, schema *cells.Schema) ([]cells.Row, error) {
	// INPUT:  cond: nil (or id = 1)
	// OUTPUT: *db.RowIterator over every row (or the matching rows)
	iter, err := execCond(d, schema, stmt.Cond)
	if err != nil {
		return nil, err
	}

	// INPUT:  Cols: ["*"], schema{Cols: [id, name]}
	// OUTPUT: colExprs: ["id", "name"]
	colExprs := stmt.Cols
	if len(colExprs) == 1 && colExprs[0] == "*" {
		colExprs = make([]interface{}, len(schema.Cols))
		for i, column := range schema.Cols {
			colExprs[i] = column.Name
		}
	}

	var output []cells.Row
	// INPUT:  nothing
	// OUTPUT: one iteration per row; stops when Valid() is false
	for iter.Valid() {
		// INPUT:  nothing
		// OUTPUT: row: [{I64 1}, {Str "alice"}]
		row := iter.Row()

		// INPUT:  len(colExprs)
		// OUTPUT: result: [{I64 1}, {Str "alice"}]
		result := make(cells.Row, len(colExprs))
		for i, expr := range colExprs {
			// INPUT:  schema, row: [{I64 1}, {Str "alice"}], expr: "name"
			// OUTPUT: &cells.Cell{TypeStr, Str: "alice"}
			value, evalErr := parser.EvalExpr(schema, row, expr)
			if evalErr != nil {
				return nil, evalErr
			}
			result[i] = *value
		}
		output = append(output, result)
		if err := iter.Next(); err != nil {
			return nil, err
		}
	}
	return output, nil
}

// INPUT:  &StmtInsert{Table: "t", Value: [{I64 3}, {Str "carol"}]}
// OUTPUT: 1, nil  (0 when a row with the same primary key already exists)
func execInsert(d *db.DB, stmt *parser.StmtInsert) (count int, err error) {
	schema, err := d.GetSchema(stmt.Table)
	if err != nil {
		return 0, err
	}
	if len(stmt.Value) != len(schema.Cols) {
		return 0, errors.New("invalid value count")
	}

	row := cells.Row(append([]cells.Cell(nil), stmt.Value...))
	keyRow := schema.NewRow()
	for _, index := range schema.PKey {
		keyRow[index] = row[index]
	}
	if found, err := d.Select(&schema, keyRow); err != nil {
		return 0, err
	} else if found {
		return 0, nil
	}

	if _, err := d.Insert(&schema, row); err != nil {
		return 0, err
	}
	return 1, nil
}

// UPDATE users
// SET age = age + 1, score = age * 2
// WHERE id = 1;
//
// INPUT:  &StmtUpdate{Table: "t", Cond: id = 1, Value: [{Column: "name", Expr: {Str "carol"}}]}
// OUTPUT: 1, nil  (the number of rows updated)
func execUpdate(d *db.DB, stmt *parser.StmtUpdate) (count int, err error) {
	schema, err := d.GetSchema(stmt.Table)
	if err != nil {
		return 0, err
	}

	iter, err := execCond(d, &schema, stmt.Cond)
	if err != nil {
		return 0, err
	}
	//row = [1, empty, empty, empty]
	updateIndices := make([]int, len(stmt.Value))

	for index, value := range stmt.Value {
		indices, err := lookupColumns(schema.Cols, []string{value.Column})
		if err != nil {
			return 0, err
		}

		if isPrimaryKey(&schema, indices[0]) {
			return 0, fmt.Errorf("cannot update primary key column %q", value.Column)
		}

		updateIndices[index] = indices[0]
	}

	for iter.Valid() {
		row := cloneRow(iter.Row())
		if err := iter.Next(); err != nil {
			return count, err
		}

		// Keep the original row for evaluating all expressions.
		originalRow := cloneRow(row)
		newValues := make([]cells.Cell, len(stmt.Value))
		for index, value := range stmt.Value {
			result, err := parser.EvalExpr(&schema, originalRow, value.Expr)
			if err != nil {
				return count, err
			}
			newValues[index] = *result
		}

		for index := range stmt.Value {
			row[updateIndices[index]] = newValues[index]
		}

		updated, err := d.Update(&schema, row)
		if err != nil {
			return count, err
		}
		if updated {
			count++
		}
	}
	return count, nil
}

// INPUT:  &StmtDelete{Table: "t", Cond: id = 2}
// OUTPUT: 1, nil  (the number of rows deleted)
func execDelete(d *db.DB, stmt *parser.StmtDelete) (count int, err error) {
	schema, err := d.GetSchema(stmt.Table)
	if err != nil {
		return 0, err
	}

	iter, err := execCond(d, &schema, stmt.Cond)
	if err != nil {
		return 0, err
	}

	for iter.Valid() {
		row := cloneRow(iter.Row())
		if err := iter.Next(); err != nil {
			return count, err
		}
		deleted, err := d.Delete(&schema, row)
		if err != nil {
			return count, err
		}
		if deleted {
			count++
		}
	}
	return count, nil
}

// INPUT:  row [{I64 1}, {Str "alice"}]
// OUTPUT: a new [{I64 1}, {Str "alice"}] sharing no backing array with the input
func cloneRow(row cells.Row) cells.Row {
	return append(cells.Row(nil), row...)
}
