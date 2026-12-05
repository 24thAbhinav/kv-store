package db

import (
	"encoding/json"
	"errors"
	"kvstore/internal/cells"
	"kvstore/internal/kv"
)

type ExprOp uint8

type DB struct {
	KV     kv.KV
	Tables map[string]cells.Schema
}

func (db *DB) Open() error {
	db.Tables = make(map[string]cells.Schema)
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
	if db.Tables == nil {
		db.Tables = make(map[string]cells.Schema)
	}

	schema, ok := db.Tables[table]
	if ok {
		return schema, nil
	}

	val, ok, err := db.KV.Get([]byte("@schema_" + table))
	if errors.Is(err, kv.ErrKeyNotFound) {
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

	db.Tables[table] = schema
	return schema, nil
}

func (db *DB) Select(schema *cells.Schema, row cells.Row) (ok bool, err error) {
	if err := validateRow(schema, row); err != nil {
		return false, err
	}

	key := row.EncodeKey(schema)

	value, success, err := db.KV.Get(key)
	if errors.Is(err, kv.ErrKeyNotFound) {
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
	return db.KV.SetEx(key, val, kv.ModeInsert)
}

func (db *DB) Upsert(schema *cells.Schema, row cells.Row) (updated bool, err error) {
	if err := validateRow(schema, row); err != nil {
		return false, err
	}
	key := row.EncodeKey(schema)
	val := row.EncodeVal(schema)
	return db.KV.SetEx(key, val, kv.ModeUpsert)
}

func (db *DB) Update(schema *cells.Schema, row cells.Row) (updated bool, err error) {
	if err := validateRow(schema, row); err != nil {
		return false, err
	}
	key := row.EncodeKey(schema)
	val := row.EncodeVal(schema)
	return db.KV.SetEx(key, val, kv.ModeUpdate)
}

func (db *DB) Delete(schema *cells.Schema, row cells.Row) (deleted bool, err error) {
	if err := validateRow(schema, row); err != nil {
		return false, err
	}
	key := row.EncodeKey(schema)

	return db.KV.Del(key)
}
