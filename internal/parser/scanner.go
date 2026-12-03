package parser

import "strings"

func (p *Parser) skipSpaces() {
	for p.pos < len(p.buf) && isSpace(p.buf[p.pos]) {
		p.pos++
	}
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

func (p *Parser) tryKeyword(kws ...string) bool {
	start := p.pos

	for _, kw := range kws {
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
	}

	return true
}

func (p *Parser) tryPunctuation(s string) bool {
	start := p.pos
	p.skipSpaces()

	if strings.HasPrefix(p.buf[p.pos:], s) {
		p.pos += len(s)
		return true
	}

	p.pos = start
	return false
}
