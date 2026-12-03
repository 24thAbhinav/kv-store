package kv

import (
	"encoding/json"
	"errors"
	"fmt"
	"kvstore/internal/cells"
	"kvstore/internal/parser"
)

type DB struct {
	KV     KV
	tables map[string]cells.Schema
}

func (db *DB) Open() error {
	db.tables = make(map[string]cells.Schema)
	return db.KV.Open()
}
func (db *DB) Close() error { return db.KV.Close() }

func validateRow(schema *cells.Schema, row cells.Row) error {
	if schema == nil {
		return errors.New("nil schema")
	}
	if len(row) != len(schema.Cols) {
		return errors.New("invalid row length")
	}
	return nil
}

// retriving the schema for cache
func (db *DB) GetSchema(table string) (cells.Schema, error) {
	if db.tables == nil {
		db.tables = make(map[string]cells.Schema)
	}

	schema, ok := db.tables[table]
	if ok {
		return schema, nil
	}

	val, ok, err := db.KV.Get([]byte("@schema_" + table))
	if errors.Is(err, ErrKeyNotFound) {
		return cells.Schema{}, errors.New("table is not found")
	}
	if err != nil {
		return cells.Schema{}, err
	}
	if !ok {
		return cells.Schema{}, errors.New("table is not found")
	}

	if err := json.Unmarshal(val, &schema); err != nil {
		return cells.Schema{}, err
	}

	db.tables[table] = schema
	return schema, nil
}

func (db *DB) Select(schema *cells.Schema, row cells.Row) (ok bool, err error) {
	if err := validateRow(schema, row); err != nil {
		return false, err
	}

	key := row.EncodeKey(schema)

	value, success, err := db.KV.Get(key)
	if errors.Is(err, ErrKeyNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	if !success {
		return false, nil
	}

	if err := row.DecodeVal(schema, value); err != nil {
		return false, err
	}

	return true, nil
}

func (db *DB) Insert(schema *cells.Schema, row cells.Row) (updated bool, err error) {
	if err := validateRow(schema, row); err != nil {
		return false, err
	}
	key := row.EncodeKey(schema)
	val := row.EncodeVal(schema)
	return db.KV.SetEx(key, val, ModeInsert)
}

func (db *DB) Upsert(schema *cells.Schema, row cells.Row) (updated bool, err error) {
	if err := validateRow(schema, row); err != nil {
		return false, err
	}
	key := row.EncodeKey(schema)
	val := row.EncodeVal(schema)
	return db.KV.SetEx(key, val, ModeUpsert)
}

func (db *DB) Update(schema *cells.Schema, row cells.Row) (updated bool, err error) {
	if err := validateRow(schema, row); err != nil {
		return false, err
	}
	key := row.EncodeKey(schema)
	val := row.EncodeVal(schema)
	return db.KV.SetEx(key, val, ModeUpdate)
}

func (db *DB) Delete(schema *cells.Schema, row cells.Row) (deleted bool, err error) {
	if err := validateRow(schema, row); err != nil {
		return false, err
	}
	key := row.EncodeKey(schema)

	return db.KV.Del(key)
}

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
// execXXX: converts AST data into schema-compatible rows
//
//	↓
//
// DB CRUD: performs the actual operation using the KV store
func (db *DB) ExecStmt(stmt interface{}) (r SQLResult, err error) {
	switch ptr := stmt.(type) {
	case *parser.StmtCreateTable:
		err = db.execCreateTable(ptr)

	case *parser.StmtSelect:
		r.Header = ptr.Cols
		r.Values, err = db.execSelect(ptr)

	case *parser.StmtInsert:
		r.Updated, err = db.execInsert(ptr)

	case *parser.StmtUpdate:
		r.Updated, err = db.execUpdate(ptr)

	case *parser.StmtDelete:
		r.Updated, err = db.execDelete(ptr)

	default:
		panic("unreachable")
	}

	return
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

func (db *DB) execCreateTable(stmt *parser.StmtCreateTable) (err error) {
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

	_, err = db.KV.SetEx(key, jsonEncoding, ModeInsert)

	if err != nil {
		return err
	}

	if db.tables == nil {
		db.tables = make(map[string]cells.Schema)
	}
	db.tables[stmt.Table] = schema

	return nil
}

// lookupColumns maps column names to their schema indexes.
// Example: [id, name] + [name, id] -> [1, 0]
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

func isPrimaryKey(schema *cells.Schema, index int) bool {
	for _, pkeyIndex := range schema.PKey {
		if pkeyIndex == index {
			return true
		}
	}
	return false
}

// makePKey builds a row from the primary-key conditions in WHERE.
// Example: WHERE id = 7 -> row with id set to 7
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
func subsetRow(row cells.Row, indices []int) cells.Row {
	subset := make(cells.Row, len(indices))
	for subsetIndex, rowIndex := range indices {
		subset[subsetIndex] = row[rowIndex]
	}
	return subset
}

func (db *DB) execSelect(stmt *parser.StmtSelect) ([]cells.Row, error) {
	schema, err := db.GetSchema(stmt.Table)
	if err != nil {
		return nil, err
	}

	indices, err := lookupColumns(schema.Cols, stmt.Cols)
	if err != nil {
		return nil, err
	}

	row, err := makePKey(&schema, stmt.Keys)
	if err != nil {
		return nil, err
	}

	found, err := db.Select(&schema, row)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}

	return []cells.Row{subsetRow(row, indices)}, nil
}

func (db *DB) execInsert(stmt *parser.StmtInsert) (count int, err error) {
	schema, err := db.GetSchema(stmt.Table)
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
	if found, err := db.Select(&schema, keyRow); err != nil {
		return 0, err
	} else if found {
		return 0, nil
	}

	if _, err := db.Insert(&schema, row); err != nil {
		return 0, err
	}
	return 1, nil
}

func (db *DB) execUpdate(stmt *parser.StmtUpdate) (count int, err error) {
	schema, err := db.GetSchema(stmt.Table)
	if err != nil {
		return 0, err
	}

	row, err := makePKey(&schema, stmt.Keys)
	if err != nil {
		return 0, err
	}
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

	if found, err := db.Select(&schema, row); err != nil {
		return 0, err
	} else if !found {
		return 0, nil
	}

	for index, value := range stmt.Value {
		row[updateIndices[index]] = value.Value
	}

	updated, err := db.Update(&schema, row)
	if err != nil {
		return 0, err
	}
	if updated {
		return 1, nil
	}
	return 0, nil
}

func (db *DB) execDelete(stmt *parser.StmtDelete) (count int, err error) {
	schema, err := db.GetSchema(stmt.Table)
	if err != nil {
		return 0, err
	}

	row, err := makePKey(&schema, stmt.Keys)
	if err != nil {
		return 0, err
	}
	found, err := db.Select(&schema, row)
	if err != nil {
		return 0, err
	}
	if !found {
		return 0, nil
	}

	deleted, err := db.Delete(&schema, row)
	if err != nil {
		return 0, err
	}
	if deleted {
		return 1, nil
	}
	return 0, nil
}
