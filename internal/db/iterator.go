package db

import (
	"errors"
	"kvstore/internal/cells"
)

// row iterators works at higher level as compared to kv iterator

// we introduce this so that both kv and ranged iterator can be allowed here although we need ranged iterator here
type KVReader interface {
	Key() []byte
	Val() []byte
	Valid() bool
	Next() error
}

type RowIterator struct {
	schema *cells.Schema
	iter   KVReader
	valid  bool
	row    cells.Row
}

func (iter *RowIterator) Valid() bool {
	return iter.valid
}

func (iter *RowIterator) Row() cells.Row {
	return iter.row
}

func (iter *RowIterator) Next() (err error) {
	if err = iter.iter.Next(); err != nil {
		return err
	}
	iter.valid, err = decodeKVIter(iter.schema, iter.iter, iter.row)
	return err
}

// Both SortedArrayIter and RangedKVIter expose Key() and Val().
func decodeKVIter(schema *cells.Schema, iter KVReader, row cells.Row) (bool, error) {
	if !iter.Valid() {
		return false, nil
	}

	currkey := iter.Key()

	err := row.DecodeKey(schema, currkey)
	if err != nil {
		if errors.Is(err, cells.ErrOutOfRange) {
			return false, nil
		}
		return false, err
	}

	err = row.DecodeVal(schema, iter.Val())
	if err != nil {
		return false, err
	}

	return true, nil
}

func (db *DB) Seek(schema *cells.Schema, row cells.Row) (*RowIterator, error) {
	key := row.EncodeKey(schema)

	iter, err := db.KV.Seek(key)

	if err != nil {
		return nil, err
	}

	rowIter := &RowIterator{
		schema: schema,
		iter:   iter,
		valid:  false,
		row:    schema.NewRow(),
	}

	rowIter.valid, err = decodeKVIter(schema, iter, rowIter.row)
	if err != nil {
		return nil, err
	}
	return rowIter, nil
}
