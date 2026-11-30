package kv

import (
	"errors"

	"kvstore/internal/cells"
)

type DB struct {
	KV KV
}

func (db *DB) Open() error  { return db.KV.Open() }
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
