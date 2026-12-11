package exec

import (
	"errors"

	"kvstore/internal/cells"
	"kvstore/internal/db"
	"kvstore/internal/parser"
)

type rangeBound struct {
	op    db.ExprOp
	value []cells.Cell
}

type rangeConstraint struct {
	keys  []int
	lower *rangeBound
	upper *rangeBound
}

// INPUT:  schema, cond: nil
// OUTPUT: *db.RowIterator over every row of the table
//
// INPUT:  schema, cond: ExprBinOp{OP_EQ, "id", 1}
// OUTPUT: *db.RowIterator over the row with id = 1
func execCond(database *db.DB, schema *cells.Schema, cond interface{}) (*db.RowIterator, error) {
	req, err := makeRange(schema, cond)
	if err != nil {
		return nil, err
	}
	return database.Range(schema, req)
}

// INPUT:  schema, cond: nil
// OUTPUT: &db.RangeReq{StartCmp: OP_GE, StopCmp: OP_LE}   // no bounds: whole table
//
// INPUT:  schema, cond: ExprBinOp{OP_EQ, "id", 1}
// OUTPUT: &db.RangeReq{StartCmp: OP_GE, StopCmp: OP_LE, Start: [1], Stop: [1]}
//
// INPUT:  schema, cond: ExprBinOp{OP_AND, id > 1, id < 5}
// OUTPUT: &db.RangeReq{StartCmp: OP_GT, StopCmp: OP_LT, Start: [1], Stop: [5]}
func makeRange(schema *cells.Schema, cond interface{}) (*db.RangeReq, error) {
	if cond == nil {
		return &db.RangeReq{
			StartCmp: db.OP_GE,
			StopCmp:  db.OP_LE,
		}, nil
	}

	if keys, ok := MatchAllEq(cond, nil); ok {
		if pkey, ok := extractPKey(schema, keys); ok {
			return &db.RangeReq{
				StartCmp: db.OP_GE,
				StopCmp:  db.OP_LE,
				Start:    pkey,
				Stop:     pkey,
			}, nil
		}
	}

	if req, ok := matchRange(schema, cond); ok {
		return req, nil
	}

	return nil, errors.New("unimplemented WHERE")
}

// INPUT:  schema{PKey: [0]}, keys: [{Column: "id", Value: {I64 1}}]
// OUTPUT: [{I64 1}], true
//
// INPUT:  schema{PKey: [0]}, keys: [{Column: "name", Value: {Str "alice"}}]
// OUTPUT: nil, false
func extractPKey(schema *cells.Schema, keys []parser.NamedCell) ([]cells.Cell, bool) {
	row, err := makePKey(schema, keys)
	if err != nil {
		return nil, false
	}

	pkey := make([]cells.Cell, len(schema.PKey))
	for i, index := range schema.PKey {
		pkey[i] = row[index]
	}
	return pkey, true
}

// INPUT:  schema{PKey: [0]}, cond: id > 1
// OUTPUT: &db.RangeReq{StartCmp: OP_GT, StopCmp: OP_LE, Start: [1]}, true
//
// INPUT:  schema{PKey: [0]}, cond: name = "alice"
// OUTPUT: nil, false
func matchRange(schema *cells.Schema, cond interface{}) (*db.RangeReq, bool) {
	constraint, ok := rangeConstraintFor(schema, cond)
	if !ok || (constraint.lower == nil && constraint.upper == nil) {
		return nil, false
	}

	req := &db.RangeReq{
		StartCmp: db.OP_GE,
		StopCmp:  db.OP_LE,
	}
	if constraint.lower != nil {
		req.StartCmp = constraint.lower.op
		req.Start = constraint.lower.value
	}
	if constraint.upper != nil {
		req.StopCmp = constraint.upper.op
		req.Stop = constraint.upper.value
	}
	return req, true
}

// INPUT:  schema{PKey: [0]}, cond: id > 1
// OUTPUT: rangeConstraint{keys: [0], lower: {op: OP_GT, value: [1]}}, true
//
// INPUT:  schema{PKey: [0]}, cond: id > 1 AND id < 5
// OUTPUT: rangeConstraint{keys: [0], lower: {op: OP_GT, value: [1]},
//
//	upper: {op: OP_LT, value: [5]}}, true
//
// INPUT:  schema{PKey: [0]}, cond: name = "alice"
// OUTPUT: rangeConstraint{}, false
func rangeConstraintFor(schema *cells.Schema, cond interface{}) (rangeConstraint, bool) {
	binop, ok := cond.(*parser.ExprBinOp)
	if !ok {
		return rangeConstraint{}, false
	}

	if binop.Op == db.OP_AND {
		left, ok := rangeConstraintFor(schema, binop.Left)
		if !ok {
			return rangeConstraint{}, false
		}
		right, ok := rangeConstraintFor(schema, binop.Right)
		if !ok || !sameIndexes(left.keys, right.keys) {
			return rangeConstraint{}, false
		}
		if left.lower != nil && right.lower != nil || left.upper != nil && right.upper != nil {
			return rangeConstraint{}, false
		}
		if left.lower == nil {
			left.lower = right.lower
		}
		if left.upper == nil {
			left.upper = right.upper
		}
		return left, true
	}

	if binop.Op != db.OP_GT && binop.Op != db.OP_GE && binop.Op != db.OP_LT && binop.Op != db.OP_LE {
		return rangeConstraint{}, false
	}

	values, indexes, ok := rangeKey(schema, binop.Left, binop.Right)
	if !ok {
		return rangeConstraint{}, false
	}
	constraint := rangeConstraint{keys: indexes}
	bound := &rangeBound{op: binop.Op, value: values}
	if binop.Op == db.OP_GT || binop.Op == db.OP_GE {
		constraint.lower = bound
	} else {
		constraint.upper = bound
	}
	return constraint, true
}

// INPUT:  schema{PKey: [0], Cols: [id, name]}, left: "id", right: {I64 1}
// OUTPUT: [{I64 1}], [0], true
//
// INPUT:  schema{PKey: [0]}, left: "name", right: {Str "alice"}   // not the primary key
// OUTPUT: nil, nil, false
func rangeKey(schema *cells.Schema, left, right interface{}) ([]cells.Cell, []int, bool) {
	if tuple, ok := left.(*parser.ExprTuple); ok {
		values, ok := tupleCells(right)
		if !ok || len(tuple.Kids) != len(schema.PKey) || len(values) != len(schema.PKey) {
			return nil, nil, false
		}
		for i, kid := range tuple.Kids {
			column, ok := kid.(string)
			if !ok || schema.Cols[schema.PKey[i]].Name != column {
				return nil, nil, false
			}
			if values[i].Type != schema.Cols[schema.PKey[i]].Type {
				return nil, nil, false
			}
		}
		return values, append([]int(nil), schema.PKey...), true
	}

	column, ok := left.(string)
	value, valueOK := right.(*cells.Cell)
	if !ok || !valueOK || len(schema.PKey) == 0 {
		return nil, nil, false
	}
	index := schema.PKey[0]
	if schema.Cols[index].Name != column || value.Type != schema.Cols[index].Type {
		return nil, nil, false
	}
	return []cells.Cell{*value}, []int{index}, true
}

// INPUT:  ExprTuple{Kids: [{I64 1}, {Str "acme"}]}
// OUTPUT: [{I64 1}, {Str "acme"}], true
//
// INPUT:  ExprTuple{Kids: [{I64 1}, "name"}]   // not all constants
// OUTPUT: nil, false
func tupleCells(expr interface{}) ([]cells.Cell, bool) {
	tuple, ok := expr.(*parser.ExprTuple)
	if !ok {
		return nil, false
	}
	values := make([]cells.Cell, len(tuple.Kids))
	for i, kid := range tuple.Kids {
		value, ok := kid.(*cells.Cell)
		if !ok {
			return nil, false
		}
		values[i] = *value
	}
	return values, true
}

// INPUT:  [0, 1], [0, 1]
// OUTPUT: true
//
// INPUT:  [0, 1], [1, 0]
// OUTPUT: false
func sameIndexes(left, right []int) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}
