package parser

import (
	"bufio"
	"bytes"
	"io"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/utils/nginx/parser/flag"
)

type lexer struct {
	reader     *bufio.Reader
	file       string
	line       int
	column     int
	inLuaBlock bool
	// luaDirective is set while the parameters of a *_by_lua_block directive are read
	luaDirective bool
	Latest       flag.Flag
}

func lex(content string) *lexer {
	return newLexer(bytes.NewBuffer([]byte(content)))
}

func newLexer(r io.Reader) *lexer {
	return &lexer{
		line:   1,
		reader: bufio.NewReader(r),
	}
}

func (s *lexer) scan() flag.Flag {
	s.Latest = s.getNextFlag()
	switch s.Latest.Type {
	case flag.Semicolon, flag.BlockStart, flag.BlockEnd:
		s.luaDirective = false
	default:
		s.luaDirective = s.luaDirective || isLuaBlock(s.Latest)
	}
	return s.Latest
}

func (s *lexer) getNextFlag() flag.Flag {
	if s.inLuaBlock {
		s.inLuaBlock = false
		flag := s.scanLuaCode()
		return flag
	}
retoFlag:
	ch := s.peek()
	switch {
	case isSpace(ch):
		s.skipWhitespace()
		goto retoFlag
	case isEOF(ch):
		return s.NewToken(flag.EOF).Lit(string(s.read()))
	case ch == ';':
		return s.NewToken(flag.Semicolon).Lit(string(s.read()))
	case ch == '{':
		s.inLuaBlock = s.luaDirective
		return s.NewToken(flag.BlockStart).Lit(string(s.read()))
	case ch == '}':
		return s.NewToken(flag.BlockEnd).Lit(string(s.read()))
	case ch == '#':
		return s.scanComment()
	case ch == '$':
		return s.scanVariable()
	case isQuote(ch):
		return s.scanQuotedString(ch)
	default:
		return s.scanKeyword()
	}
}

func (s *lexer) scanLuaCode() flag.Flag {
	ret := s.NewToken(flag.LuaCode)
	depth := 0
	code := strings.Builder{}

	for {
		ch := s.read()
		if isEOF(ch) {
			panic("unexpected end of file while scanning lua code, maybe an unclosed block?")
		}
		if ch == '}' && depth == 0 {
			_ = s.reader.UnreadRune()
			return ret.Lit(strings.TrimRight(strings.Trim(code.String(), "\n"), "\n  "))
		}
		code.WriteRune(ch)

		// braces in lua strings and comments don't belong to the block
		switch {
		case ch == '{':
			depth++
		case ch == '}':
			depth--
		case ch == '"' || ch == '\'':
			s.scanLuaString(&code, ch)
		case ch == '[':
			s.scanLuaLongBracket(&code)
		case ch == '-' && s.peek() == '-':
			code.WriteRune(s.read())
			if s.peek() == '[' {
				code.WriteRune(s.read())
				if s.scanLuaLongBracket(&code) {
					continue
				}
			}
			for ch := s.peek(); !isEndOfLine(ch) && !isEOF(ch); ch = s.peek() {
				code.WriteRune(s.read())
			}
		}
	}
}

// scanLuaString copies a quoted lua string after its opening quote.
func (s *lexer) scanLuaString(code *strings.Builder, quote rune) {
	for !isEOF(s.peek()) {
		ch := s.read()
		code.WriteRune(ch)
		if ch == '\\' && !isEOF(s.peek()) {
			code.WriteRune(s.read())
			continue
		}
		if ch == quote || ch == '\n' {
			return
		}
	}
}

// scanLuaLongBracket copies a [[...]] or [==[...]==] text after its first
// bracket. It returns false when no long bracket starts here.
func (s *lexer) scanLuaLongBracket(code *strings.Builder) bool {
	end := "]"
	for s.peek() == '=' {
		code.WriteRune(s.read())
		end += "="
	}
	if s.peek() != '[' {
		return false
	}
	end += "]"

	var text strings.Builder
	for !isEOF(s.peek()) && !strings.HasSuffix(text.String(), end) {
		text.WriteRune(s.read())
	}
	code.WriteString(text.String())
	return true
}

func (s *lexer) peek() rune {
	r, _, _ := s.reader.ReadRune()
	_ = s.reader.UnreadRune()
	return r
}

type runeCheck func(rune) bool

func (s *lexer) readUntil(until runeCheck) string {
	var buf bytes.Buffer
	buf.WriteRune(s.read())

	for {
		if ch := s.peek(); isEOF(ch) {
			break
		} else if until(ch) {
			break
		} else {
			buf.WriteRune(s.read())
		}
	}

	return buf.String()
}

func (s *lexer) NewToken(tokenType flag.Type) flag.Flag {
	return flag.Flag{
		Type:   tokenType,
		Line:   s.line,
		Column: s.column,
	}
}

func (s *lexer) readWhile(while runeCheck) string {
	var buf bytes.Buffer
	buf.WriteRune(s.read())

	for {
		if ch := s.peek(); while(ch) {
			buf.WriteRune(s.read())
		} else {
			break
		}
	}
	return buf.String()
}

func (s *lexer) skipWhitespace() {
	s.readWhile(isSpace)
}

func (s *lexer) scanComment() flag.Flag {
	return s.NewToken(flag.Comment).Lit(s.readUntil(isEndOfLine))
}

func (s *lexer) scanQuotedString(delimiter rune) flag.Flag {
	var buf bytes.Buffer
	tok := s.NewToken(flag.QuotedString)
	_, _ = buf.WriteRune(s.read())
	for {
		ch := s.read()

		if ch == rune(flag.EOF) {
			panic("unexpected end of file while scanning a string, maybe an unclosed quote?")
		}

		if ch == '\\' && (s.peek() == delimiter) {
			buf.WriteRune(ch)
			buf.WriteRune(s.read())
			continue
		}

		_, _ = buf.WriteRune(ch)
		if ch == delimiter {
			break
		}
	}

	return tok.Lit(buf.String())
}

func (s *lexer) scanKeyword() flag.Flag {
	var buf bytes.Buffer
	tok := s.NewToken(flag.Keyword)
	prev := s.read()
	buf.WriteRune(prev)
	for {
		ch := s.peek()

		if isSpace(ch) || isEOF(ch) || ch == ';' {
			break
		}

		if ch == '{' {
			if prev == '$' {
				buf.WriteString(s.readUntil(func(r rune) bool {
					return r == '}'
				}))
				prev = s.read() //consume latest '}'
				buf.WriteRune(prev)
				continue
			}
			break
		}
		prev = s.read()
		buf.WriteRune(prev)
	}

	return tok.Lit(buf.String())
}

func (s *lexer) scanVariable() flag.Flag {
	tok := s.scanKeyword()
	tok.Type = flag.Variable
	return tok
}

func (s *lexer) read() rune {
	ch, _, err := s.reader.ReadRune()
	if err != nil {
		return rune(flag.EOF)
	}

	if ch == '\n' {
		s.column = 1
		s.line++
	} else {
		s.column++
	}
	return ch
}

func isQuote(ch rune) bool {
	return ch == '"' || ch == '\'' || ch == '`'
}

func isSpace(ch rune) bool {
	return ch == ' ' || ch == '\t' || isEndOfLine(ch)
}

func isEOF(ch rune) bool {
	return ch == rune(flag.EOF)
}

func isEndOfLine(ch rune) bool {
	return ch == '\r' || ch == '\n'
}

func isLuaBlock(t flag.Flag) bool {
	return t.Type == flag.Keyword && strings.HasSuffix(t.Literal, "_by_lua_block")
}
