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

func execCond(database *db.DB, schema *cells.Schema, cond interface{}) (*db.RowIterator, error) {
	req, err := makeRange(schema, cond)
	if err != nil {
		return nil, err
	}
	return database.Range(schema, req)
}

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
