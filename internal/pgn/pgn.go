// Package pgn reads PGN movetext into a tree: moves, variations, comments with their [%cal]/[%csl] shapes, and all
// NAGs of a move. It only deals with syntax; whether moves are legal is decided elsewhere.
package pgn

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Node is one move with everything annotated on it.
type Node struct {
	SAN      string
	NAGs     []int    // all NAGs, in file order
	Comment  string   // text with [%cal]/[%csl] removed, whitespace collapsed
	Arrows   []string // e.g. "Gg1f3", in file order
	Circles  []string // e.g. "Rf5"
	Children []*Node  // [0] is the main line

	raw []string // comment blocks as read
}

// Game is one chapter.
type Game struct {
	Headers map[string]string
	Moves   []*Node // first moves; [0] main line
}

type kind int

const (
	tSAN kind = iota
	tNAG
	tComment
	tOpen
	tClose
	tResult
	tTag
)

type token struct {
	kind kind
	text string
	key  string // for tTag
}

var (
	shapeRe  = regexp.MustCompile(`\[%(cal|csl) ([^\]]*)\]`)
	moveNoRe = regexp.MustCompile(`^\d+\.+`)
)

// Parse reads every game in data.
func Parse(data []byte) ([]Game, error) {
	toks, err := tokenize(string(data))
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks}
	var games []Game
	for p.i < len(p.toks) {
		g := Game{Headers: map[string]string{}}
		for p.i < len(p.toks) && p.toks[p.i].kind == tTag {
			g.Headers[p.toks[p.i].key] = p.toks[p.i].text
			p.i++
		}
		if err := p.line(&g.Moves, 0); err != nil {
			return nil, fmt.Errorf("game %d (%s): %w", len(games)+1, g.Headers["Event"], err)
		}
		finish(g.Moves)
		games = append(games, g)
	}
	return games, nil
}

type parser struct {
	toks []token
	i    int
}

// line reads moves into *list until the end of the variation (depth > 0) or the game result (depth 0).
func (p *parser) line(list *[]*Node, depth int) error {
	cur := list
	var siblings *[]*Node // list holding the last move, for "(" alternatives
	var last *Node
	for p.i < len(p.toks) {
		t := p.toks[p.i]
		p.i++
		switch t.kind {
		case tSAN:
			n := &Node{SAN: t.text}
			*cur = append(*cur, n)
			siblings, last, cur = cur, n, &n.Children
		case tNAG:
			if last == nil {
				return errors.New("NAG before any move")
			}
			v, err := strconv.Atoi(t.text)
			if err != nil {
				return fmt.Errorf("bad NAG $%s", t.text)
			}
			last.NAGs = append(last.NAGs, v)
		case tComment:
			if last != nil {
				last.raw = append(last.raw, t.text)
			}
		case tOpen:
			if siblings == nil {
				return errors.New("variation before any move")
			}
			if err := p.line(siblings, depth+1); err != nil {
				return err
			}
		case tClose:
			if depth == 0 {
				return errors.New("unmatched )")
			}
			return nil
		case tResult:
			if depth > 0 {
				return errors.New("result inside a variation")
			}
			return nil
		case tTag:
			return errors.New("header inside movetext")
		}
	}
	if depth > 0 {
		return errors.New("unterminated variation")
	}
	return errors.New("missing game result")
}

// finish turns raw comment blocks into text and shapes.
func finish(ns []*Node) {
	for _, n := range ns {
		raw := strings.Join(n.raw, " ")
		for _, m := range shapeRe.FindAllStringSubmatch(raw, -1) {
			for _, item := range strings.Split(m[2], ",") {
				if item = strings.TrimSpace(item); item == "" {
					continue
				}
				if m[1] == "cal" {
					n.Arrows = append(n.Arrows, item)
				} else {
					n.Circles = append(n.Circles, item)
				}
			}
		}
		n.Comment = strings.Join(strings.Fields(shapeRe.ReplaceAllString(raw, "")), " ")
		n.raw = nil
		finish(n.Children)
	}
}

func tokenize(s string) ([]token, error) {
	var out []token
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '{':
			end := strings.IndexByte(s[i+1:], '}')
			if end < 0 {
				return nil, errors.New("unterminated comment")
			}
			out = append(out, token{kind: tComment, text: s[i+1 : i+1+end]})
			i += end + 2
		case c == '(':
			out = append(out, token{kind: tOpen})
			i++
		case c == ')':
			out = append(out, token{kind: tClose})
			i++
		case c == '[':
			tok, n, err := tagPair(s[i:])
			if err != nil {
				return nil, err
			}
			out = append(out, tok)
			i += n
		case c == '$':
			j := i + 1
			for j < len(s) && s[j] >= '0' && s[j] <= '9' {
				j++
			}
			out = append(out, token{kind: tNAG, text: s[i+1 : j]})
			i = j
		default:
			j := i
			for j < len(s) && !strings.ContainsRune(" \t\r\n(){}$", rune(s[j])) {
				j++
			}
			word := s[i:j]
			i = j
			switch word {
			case "*", "1-0", "0-1", "1/2-1/2":
				out = append(out, token{kind: tResult, text: word})
				continue
			}
			if word = moveNoRe.ReplaceAllString(word, ""); word != "" {
				out = append(out, token{kind: tSAN, text: word})
			}
		}
	}
	return out, nil
}

// tagPair reads `[Key "Value"]` at the start of s and returns the token and its length.
func tagPair(s string) (token, int, error) {
	sp := strings.IndexAny(s, " \t")
	q := strings.IndexByte(s, '"')
	if sp < 0 || q < 0 || q < sp {
		return token{}, 0, errors.New("bad header")
	}
	key := strings.TrimSpace(s[1:sp])
	var val strings.Builder
	i := q + 1
	for ; i < len(s) && s[i] != '"'; i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		val.WriteByte(s[i])
	}
	end := strings.IndexByte(s[i:], ']')
	if i >= len(s) || end < 0 {
		return token{}, 0, errors.New("unterminated header")
	}
	return token{kind: tTag, key: key, text: val.String()}, i + end + 1, nil
}
