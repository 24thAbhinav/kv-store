package parser

type Parser struct {
	buf string
	pos int
}

func NewParser(s string) Parser {
	return Parser{buf: s, pos: 0}
}

func (p *Parser) ParseStmt() (interface{}, error) {
	return p.parseStmt()
}
