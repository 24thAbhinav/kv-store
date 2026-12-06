package parser

import "kvstore/internal/cells"

// Example SQL:
// SELECT a,b FROM t WHERE c=1 AND d='e';
//
// Parsed representation:
//
// StmtSelect{
//     table: "t",
//     cols:  []string{"a", "b"},
//     keys:  []NamedCell{
//         {column: "c", value: Cell{Type: TypeI64, I64: 1}},
//         {column: "d", value: Cell{Type: TypeStr, Str: []byte("e")}},
//     },
// }

// StmtSelect represents a parsed SELECT statement.
// Example: SELECT id FROM users WHERE id = 7 -> Table, Cols, and Keys.
type StmtSelect struct {
	// Table is the table being queried.
	Table string
	// Cols contains the columns returned by SELECT, in result order. of interface because right side can be an expression not just column
	Cols []interface{} // ExprUnOp | ExprBinOp | string | *Cell
	// Keys contains the WHERE conditions used to identify the row.
	// Keys []NamedCell
	Cond interface{}
}

// Represents one WHERE condition.
//
// Example: c=1
//
//	NamedCell{
//	    column: "c",
//	    value:  Cell{Type: TypeI64, I64: 1},
//	}
//
// NamedCell represents one named condition such as name = 'Ada'.
type NamedCell struct {
	Column string
	Value  cells.Cell
}

// Example SQL:
// CREATE TABLE users (id INT, name STRING, PRIMARY KEY (id));
//
// Parsed representation:
//
//	StmtCreatTable{
//	    table: "users",
//	    cols: []cells.Column{
//	        {Name: "id", Type: cells.TypeI64},
//	        {Name: "name", Type: cells.TypeStr},
//	    },
//	    pkey: []string{"id"},
//	}
type StmtCreateTable struct {
	Table string
	Cols  []cells.Column
	Pkey  []string
}

// Example SQL:
// INSERT INTO users VALUES (1, 'Ada');
//
// Parsed representation:
//
//	StmtInsert{
//	    table: "users",
//	    value: []cells.Cell{
//	        {Type: cells.TypeI64, I64: 1},
//	        {Type: cells.TypeStr, Str: []byte("Ada")},
//	    },
//	}
type StmtInsert struct {
	Table string
	Value []cells.Cell
}

// Example SQL:
// UPDATE users SET name = 'Grace' WHERE id = 1;
//
// Parsed representation:
//
//	StmtUpdate{
//	    table: "users",
//	    keys:  []NamedCell{{column: "id", value: cells.Cell{Type: cells.TypeI64, I64: 1}}},
//	    value: []NamedCell{{column: "name", value: cells.Cell{Type: cells.TypeStr, Str: []byte("Grace")}}},
//	}
type StmtUpdate struct {
	Table string
	// Keys  []NamedCell
	Cond  interface{}
	Value []ExprAssign
}

// this is done because now we have expressions on right side of =
// For:
// UPDATE users SET a = a - b;
// It represents:
//
//	ExprAssign {
//	    column: "a",
//	    expr:   ExprBinOp(SUB, "a", "b")
//	}
type ExprAssign struct {
	Column string
	Expr   interface{}
}

// Example SQL:
// DELETE FROM users WHERE id = 1;
//
// Parsed representation:
//
//	StmtDelete{
//	    table: "users",
//	    keys:  []NamedCell{{column: "id", value: cells.Cell{Type: cells.TypeI64, I64: 1}}},
//	}
type StmtDelete struct {
	Table string
	Cond  interface{}
}
