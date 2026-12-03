package parser

import (
	"errors"
	"strconv"

	"kvstore/internal/cells"
)

func (p *Parser) parseValue(out *cells.Cell) error {
	p.skipSpaces()
	if p.pos >= len(p.buf) {
		return errors.New("expect value")
	}

	ch := p.buf[p.pos]
	if ch == '"' || ch == '\'' {
		return p.parseString(out)
	}
	if isDigit(ch) || ch == '-' || ch == '+' {
		return p.parseInt(out)
	}
	return errors.New("expect value")
}

func (p *Parser) parseInt(out *cells.Cell) error {
	start := p.pos

	if p.pos < len(p.buf) && (p.buf[p.pos] == '-' || p.buf[p.pos] == '+') {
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

	value, err := strconv.ParseInt(p.buf[start:p.pos], 10, 64)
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

	quote := p.buf[p.pos]
	if quote != '\'' && quote != '"' {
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

		if ch == quote {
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
