package db

import "kvstore/internal/cells"

const (
	OP_SUB ExprOp = 1
	OP_ADD ExprOp = 2
	OP_DIV ExprOp = 3
	OP_MUL ExprOp = 4

	OP_LE ExprOp = 12
	OP_GE ExprOp = 13
	OP_LT ExprOp = 14
	OP_GT ExprOp = 15

	OP_OR  ExprOp = 16
	OP_AND ExprOp = 17
	OP_NOT ExprOp = 18

	OP_EQ  ExprOp = 19
	OP_NE  ExprOp = 20
	OP_NEG ExprOp = 21
)

type RangeReq struct {
	StartCmp ExprOp
	StopCmp  ExprOp
	Start    []cells.Cell
	Stop     []cells.Cell
}

func (db *DB) Range(schema *cells.Schema, req *RangeReq) (*RowIterator, error) {
	start := cells.EncodeKeyPrefix(
		schema,
		req.Start,
		suffixPositive(req.StartCmp),
	)

	stop := cells.EncodeKeyPrefix(
		schema,
		req.Stop,
		suffixPositive(req.StopCmp),
	)

	desc := isDescending(req.StartCmp)

	iter, err := db.KV.Range(start, stop, desc)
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

func isDescending(op ExprOp) bool {
	return op != OP_GE && op != OP_GT
}

func suffixPositive(op ExprOp) bool {
	return op == OP_LE || op == OP_GT
}
