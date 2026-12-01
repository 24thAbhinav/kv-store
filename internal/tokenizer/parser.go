package parser

import (
	"errors"
	"strings"
	"strconv"
	"kvstore/internal/cells"
)

type Parser struct {
	buf string
	pos int
}

func (p *Parser) skipSpaces() {
	for p.pos < len(p.buf) && isSpace(p.buf[p.pos]) {
		p.pos++
	}
}

func NewParser(s string) Parser {
	return Parser{buf: s, pos: 0}
}

func (p *Parser) tryName() (string, bool) {
	start := p.pos
	p.skipSpaces()

	if p.pos >= len(p.buf) || !isNameStart(p.buf[p.pos]) {
		p.pos = start
		return "", false
	}

	nameStart := p.pos
	p.pos++

	for p.pos < len(p.buf) && isNameContinue(p.buf[p.pos]) {
		p.pos++
	}

	return p.buf[nameStart:p.pos], true
}

func isSeparator(ch byte) bool {
	return ch < 128 && !isNameContinue(ch)
}
func isSpace(ch byte) bool {
	switch ch {
	case '\t', '\n', '\v', '\f', '\r', ' ':
		return true
	}
	return false
}
func isAlpha(ch byte) bool {
	return 'a' <= (ch|32) && (ch|32) <= 'z'
}
func isDigit(ch byte) bool {
	return '0' <= ch && ch <= '9'
}
func isNameStart(ch byte) bool {
	return isAlpha(ch) || ch == '_'
}
func isNameContinue(ch byte) bool {
	return isAlpha(ch) || isDigit(ch) || ch == '_'
}

func (p *Parser) tryKeyword(kw string) bool {
	start := p.pos
	p.skipSpaces()

	end := p.pos + len(kw)

	if end > len(p.buf) {
		p.pos = start
		return false
	}

	if !strings.EqualFold(p.buf[p.pos:end], kw) {
		p.pos = start
		return false
	}

	if end < len(p.buf) && !isSeparator(p.buf[end]) {
		p.pos = start
		return false
	}

	p.pos = end
	return true
}

func (p *Parser) parseValue(out *cells.Cell) error {
	p.skipSpaces()
	if p.pos >= len(p.buf) {
		return errors.New("expect value")
	}
	ch := p.buf[p.pos]
	if ch == '"' || ch == '\'' {
		return p.parseString(out)
	} else if isDigit(ch) || ch == '-' || ch == '+' {
		return p.parseInt(out)
	} else {
		return errors.New("expect value")
	}
}

func (p *Parser) parseInt(out *cells.Cell) error {
    start := p.pos

    if p.pos < len(p.buf) &&
        (p.buf[p.pos] == '-' || p.buf[p.pos] == '+') {
        p.pos++
    }

    digitStart := p.pos

    for p.pos < len(p.buf) && isDigit(p.buf[p.pos]) {
        p.pos++
    }

    if p.pos == digitStart {
        p.pos = start
        return errors.New("invalid integer")
    }

    s := p.buf[start:p.pos]

    value, err := strconv.ParseInt(s, 10, 64)
    if err != nil {
        p.pos = start
        return err
    }

    out.Type = cells.TypeI64
    out.I64 = value

    return nil
}

func (p *Parser) parseString(out *cells.Cell) error {
    start := p.pos

    if p.pos >= len(p.buf) {
        return errors.New("expected string")
    }

    oq := p.buf[p.pos]

    if oq != '\'' && oq != '"' {
        return errors.New("expected opening quote")
    }

    p.pos++

    var data []byte

    for p.pos < len(p.buf) {
        ch := p.buf[p.pos]

        if ch == '\\' {
            p.pos++

            if p.pos >= len(p.buf) {
                p.pos = start
                return errors.New("incomplete escape")
            }

            data = append(data, p.buf[p.pos])
            p.pos++
            continue
        }

        if ch == oq {
            p.pos++
            out.Type = cells.TypeStr
            out.Str = data
            return nil
        }

        data = append(data, ch)
        p.pos++
    }

    p.pos = start
    return errors.New("unterminated string")
}


type StmtSelect struct {
    table string
    cols  []string
    keys  []NamedCell
}
type NamedCell struct {
    column string
    value  Cell
}
