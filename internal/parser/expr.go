package parser

import (
	"errors"
	"fmt"

	"kvstore/internal/cells"
	"kvstore/internal/db"
)

type ExprTuple struct {
	Kids []interface{}
}

// Unary expression: -a, NOT a
type ExprUnOp struct {
	op  db.ExprOp
	kid interface{}
}

// Binary expression: a + b, a = b, a AND b
type ExprBinOp struct {
	Op    db.ExprOp
	Left  interface{}
	Right interface{}
}

// Entry point for expression parsing.
func (p *Parser) parseExpr() (interface{}, error) {
	return p.parseOr()
}

// OR has the lowest precedence.
func (p *Parser) parseOr() (interface{}, error) {
	return p.parseBinop(
		[]string{"OR"},
		[]db.ExprOp{db.OP_OR},
		p.parseAnd,
	)
}

// AND has higher precedence than OR.
func (p *Parser) parseAnd() (interface{}, error) {
	return p.parseBinop(
		[]string{"AND"},
		[]db.ExprOp{db.OP_AND},
		p.parseNot,
	)
}

// NOT is a unary operator.
func (p *Parser) parseNot() (expr interface{}, err error) {
	if p.tryKeyword("NOT") {
		kid, err := p.parseNot()
		if err != nil {
			return nil, err
		}

		return &ExprUnOp{
			op:  db.OP_NOT,
			kid: kid,
		}, nil
	}

	return p.parseCmp()
}

// Comparison operators.
func (p *Parser) parseCmp() (interface{}, error) {
	return p.parseBinop(
		[]string{"=", "!=", "<>", "<=", ">=", "<", ">"},
		[]db.ExprOp{
			db.OP_EQ,
			db.OP_NE,
			db.OP_NE,
			db.OP_LE,
			db.OP_GE,
			db.OP_LT,
			db.OP_GT,
		},
		p.parseAdd,
	)
}

// Addition and subtraction.
func (p *Parser) parseAdd() (interface{}, error) {
	return p.parseBinop(
		[]string{"+", "-"},
		[]db.ExprOp{db.OP_ADD, db.OP_SUB},
		p.parseMul,
	)
}

// Multiplication and division.
func (p *Parser) parseMul() (interface{}, error) {
	return p.parseBinop(
		[]string{"*", "/"},
		[]db.ExprOp{db.OP_MUL, db.OP_DIV},
		p.parseNeg,
	)
}

// Unary negation.
func (p *Parser) parseNeg() (expr interface{}, err error) {
	if p.tryPunctuation("-") {
		kid, err := p.parseNeg()
		if err != nil {
			return nil, err
		}

		return &ExprUnOp{
			op:  db.OP_NEG,
			kid: kid,
		}, nil
	}

	return p.parseAtom()
}

// Common implementation for binary operators.
func (p *Parser) parseBinop(
	tokens []string,
	ops []db.ExprOp,
	inner func() (interface{}, error),
) (interface{}, error) {
	left, err := inner()
	if err != nil {
		return nil, err
	}

	for {
		found := false

		for i, token := range tokens {
			matched := false

			if token == "OR" || token == "AND" {
				matched = p.tryKeyword(token)
			} else {
				matched = p.tryPunctuation(token)
			}

			if matched {
				right, err := inner()
				if err != nil {
					return nil, err
				}

				left = &ExprBinOp{
					Op:    ops[i],
					Left:  left,
					Right: right,
				}

				found = true
				break
			}
		}

		if !found {
			break
		}
	}

	return left, nil
}

// Atom: column name, constant, or parenthesized expression.
func (p *Parser) parseAtom() (expr interface{}, err error) {
	// Handle parentheses.
	if p.tryPunctuation("(") {
		p.pos--
		return p.parseTuple()
		// expr, err = p.parseExpr()
		// if err != nil {
		// 	return nil, err
		// }

		// if !p.tryPunctuation(")") {
		// 	return nil, errors.New("expected closing parenthesis")
		// }

		// return expr, nil
	}

	// Handle column names.
	if name, ok := p.tryName(); ok {
		return name, nil
	}

	// Handle constant values.
	cell := &cells.Cell{}
	if err := p.parseValue(cell); err != nil {
		return nil, err
	}

	return cell, nil
}

// Evaluate an expression against a row.
//
// INPUT:  schema{Cols: [id, age]}, row [{I64 1}, {I64 30}], expr: ExprBinOp{OP_ADD, "age", {I64 5}}
// OUTPUT: &cells.Cell{TypeI64, I64: 35}, nil
//
// INPUT:  schema{Cols: [id, age]}, row [{I64 1}, {I64 30}], expr: "name"
// OUTPUT: nil, error `unknown column: name`
func EvalExpr(
	schema *cells.Schema,
	row cells.Row,
	expr interface{},
) (*cells.Cell, error) {

	switch e := expr.(type) {

	case string:
		// Find the column by name.
		for i, col := range schema.Cols {
			if col.Name == e {
				if i >= len(row) {
					return nil, fmt.Errorf(
						"column index out of range: %s", e,
					)
				}

				return &row[i], nil
			}
		}

		return nil, fmt.Errorf("unknown column: %s", e)

	case *cells.Cell:
		// Constants are already evaluated.
		return e, nil

	case *ExprUnOp:
		// Evaluate the unary operand first.
		kid, err := EvalExpr(schema, row, e.kid)
		if err != nil {
			return nil, err
		}

		switch e.op {
		case db.OP_NEG:
			if kid.Type != cells.TypeI64 {
				return nil, fmt.Errorf("negation requires an integer")
			}

			return &cells.Cell{
				Type: cells.TypeI64,
				I64:  -kid.I64,
			}, nil

		default:
			return nil, fmt.Errorf(
				"unsupported unary operator: %v", e.op,
			)
		}

	case *ExprBinOp:
		// Evaluate both operands.
		left, err := EvalExpr(schema, row, e.Left)
		if err != nil {
			return nil, err
		}

		right, err := EvalExpr(schema, row, e.Right)
		if err != nil {
			return nil, err
		}

		// Arithmetic currently supports integers.
		if left.Type != cells.TypeI64 ||
			right.Type != cells.TypeI64 {
			return nil, fmt.Errorf(
				"arithmetic requires integer operands",
			)
		}

		switch e.Op {
		case db.OP_ADD:
			return &cells.Cell{
				Type: cells.TypeI64,
				I64:  left.I64 + right.I64,
			}, nil

		case db.OP_SUB:
			return &cells.Cell{
				Type: cells.TypeI64,
				I64:  left.I64 - right.I64,
			}, nil

		case db.OP_MUL:
			return &cells.Cell{
				Type: cells.TypeI64,
				I64:  left.I64 * right.I64,
			}, nil

		case db.OP_DIV:
			if right.I64 == 0 {
				return nil, fmt.Errorf("division by zero")
			}

			return &cells.Cell{
				Type: cells.TypeI64,
				I64:  left.I64 / right.I64,
			}, nil

		default:
			return nil, fmt.Errorf(
				"unsupported binary operator: %v", e.Op,
			)
		}

	default:
		return nil, fmt.Errorf(
			"unsupported expression type: %T", expr,
		)
	}
}
func (p *Parser) parseTuple() (expr interface{}, err error) {
	if !p.tryPunctuation("(") {
		return nil, errors.New("expect (")
	}

	first, err := p.parseExpr()
	if err != nil {
		return nil, err
	}

	if !p.tryPunctuation(",") {
		if !p.tryPunctuation(")") {
			return nil, errors.New("expect )")
		}
		return first, nil
	}

	tuple := &ExprTuple{Kids: []interface{}{first}}
	for {
		item, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		tuple.Kids = append(tuple.Kids, item)

		if p.tryPunctuation(",") {
			continue
		}
		if !p.tryPunctuation(")") {
			return nil, errors.New("expect )")
		}
		return tuple, nil
	}
}
