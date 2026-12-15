// Package symbols finds the declarations of a text, in most languages,
// which go to symbol lists.
package symbols

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

// Symbol is a declaration of a document, as go to symbol lists it: the
// line it is on, its name, which quick open matches, and its kind.
type Symbol struct {
	Line   int
	Name   string
	Detail string // the rest of the declaration, shortened
	Kind   string
	Depth  int // how far it is indented, in columns
	Col    int // where the name starts on its line, in runes
	Owner  string
	End    int
}

// declaration finds the lines that declare something, in most languages:
// a keyword, after modifiers, then a name.
var declaration = regexp.MustCompile(`^(\s*)(?:(?:export|pub(?:\([^)]*\))?|public|private|protected|internal|static|async|abstract|final|default|override|open|sealed|data|inline|unsafe|extern|declare)\s+)*(func|def|class|type|fn|function|interface|struct|enum|trait|impl|module|object|protocol|extension|union|macro)\b\s*(.*)$`)

const MaxLines = 200_000

// Find lists the declarations of a text, or, in Markdown, its headings.
func Find(snap ui.TextSnapshot, markdown bool) []Symbol {
	if snap.LineCount() > MaxLines {
		return nil
	}
	if markdown {
		return Headings([]byte(snap.String()), 0, goldmark.DefaultParser())
	}
	return declarations(snap, false)
}

func Headings(source []byte, skip int, markdown parser.Parser) []Symbol {
	root := markdown.Parse(text.NewReader(source))
	var headings []Symbol
	line, start := skip, 0
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		heading, ok := node.(*ast.Heading)
		if !entering || !ok || heading.Lines().Len() == 0 {
			return ast.WalkContinue, nil
		}
		position := heading.Lines().At(0).Start
		for cursor := start; cursor < position; cursor++ {
			if source[cursor] == '\n' {
				line++
				start = cursor + 1
			}
		}
		var title strings.Builder
		_ = ast.Walk(heading, func(child ast.Node, opening bool) (ast.WalkStatus, error) {
			if opening {
				switch part := child.(type) {
				case *ast.Text:
					title.Write(part.Value(source))
					if part.SoftLineBreak() || part.HardLineBreak() {
						title.WriteByte(' ')
					}
				case *ast.String:
					title.Write(part.Value)
				case *ast.AutoLink:
					title.Write(part.Label(source))
				}
			}
			return ast.WalkContinue, nil
		})
		if name := strings.TrimSpace(title.String()); name != "" {
			headings = append(headings, Symbol{Line: line, Col: utf8.RuneCount(source[start:position]), Name: name,
				Kind: "heading", Detail: strings.Repeat("#", heading.Level), Depth: 2 * (heading.Level - 1)})
		}
		return ast.WalkSkipChildren, nil
	})
	return headings
}

var scriptMethod = regexp.MustCompile(`^(\s*)(?:(?:public|private|protected|readonly|static|abstract|override|async|[gs]et)\s+)*([#$\pL_][$\pL\pN_]*)\??\s*((?:<[^>]+>)?\s*\(.*)$`)
var scriptFunction = regexp.MustCompile(`^(\s*)(?:(?:export|default)\s+)*(?:const|let|var)\s+([\pL_$][$\pL\pN_]*)(?:\s*:[^=]+)?\s*=\s*(?:async\s+)?((?:function\b.*|(?:<[^>]+>\s*)?(?:\([^)]*\)|[\w$]+)\s*(?::[^=]+)?=>.*))$`)

func Script(snap ui.TextSnapshot) []Symbol {
	if snap.LineCount() > MaxLines {
		return nil
	}
	return declarations(snap, true)
}

type scriptScope struct {
	owner   string
	braces  int
	quote   byte
	comment bool
}

func (scope *scriptScope) scan(line string) {
	for index := 0; index < len(line); index++ {
		char := line[index]
		switch {
		case scope.comment:
			if strings.HasPrefix(line[index:], "*/") {
				scope.comment = false
				index++
			}
		case scope.quote != 0:
			if char == '\\' {
				index++
			} else if char == scope.quote {
				scope.quote = 0
			}
		case char == '\'' || char == '"' || char == '`':
			scope.quote = char
		case strings.HasPrefix(line[index:], "//"):
			return
		case strings.HasPrefix(line[index:], "/*"):
			scope.comment = true
			index++
		case char == '{':
			scope.braces++
		case char == '}':
			scope.braces = max(0, scope.braces-1)
		}
	}
	if scope.quote != '`' {
		scope.quote = 0
	}
}

func declarations(snap ui.TextSnapshot, script bool) []Symbol {
	var out []Symbol
	var scope scriptScope
	for line := range snap.LineCount() {
		start, end := snap.LineRange(line)
		if !script && end-start > 400 {
			continue
		}
		text := snap.Slice(start, end)
		braces := scope.braces
		if script {
			hidden := scope.comment || scope.quote != 0
			scope.scan(text)
			if braces == 0 {
				scope.owner = ""
			}
			if hidden || end-start > 400 {
				continue
			}
		}
		sym, ok := declare(text)
		if script {
			if ok && (sym.Kind == "class" || sym.Kind == "interface") && braces == 0 && scope.braces > 0 {
				scope.owner = sym.Name
			} else if !ok {
				match, kind := scriptFunction.FindStringSubmatchIndex(text), "function"
				if match == nil && scope.owner != "" && braces == 1 {
					match, kind = scriptMethod.FindStringSubmatchIndex(text), "method"
				}
				if match == nil {
					continue
				}
				detail, _, _ := strings.Cut(text[match[6]:match[7]], "=>")
				sym = Symbol{Name: text[match[4]:match[5]], Kind: kind, Depth: columns(text[:match[3]]),
					Col: utf8.RuneCountInString(text[:match[4]]), Detail: strings.TrimRight(detail, " {;")}
				if kind == "method" {
					sym.Owner = scope.owner
				}
				ok = true
			}
		}
		if ok {
			sym.Line = line
			out = append(out, sym)
		}
	}
	return out
}

// declare reads a line declaring something: its name and kind.
func declare(text string) (Symbol, bool) {
	m := declaration.FindStringSubmatch(text)
	if m == nil {
		return Symbol{}, false
	}
	kw, rest := m[2], m[3]
	// A method's receiver comes first in Go: func (a *app) name(…).
	receiver := ""
	if kw == "func" && strings.HasPrefix(rest, "(") {
		if end := strings.IndexByte(rest, ')'); end > 0 {
			if f := strings.Fields(rest[1:end]); len(f) > 0 {
				receiver = strings.TrimLeft(f[len(f)-1], "*")
			}
			rest = strings.TrimLeftFunc(rest[end+1:], unicode.IsSpace)
		}
	}
	name := rest
	if end := strings.IndexFunc(rest, func(r rune) bool { return !isWordRune(r) && r != '$' && r != '.' && r != '!' }); end >= 0 {
		name = rest[:end]
	}
	if name == "" || kw == "type" && rest != "" && rest[0] == '(' {
		return Symbol{}, false // an anonymous function, or a group of types
	}
	// The rest of the declaration, as a function's parameters, and the
	// type a method is of.
	detail := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(rest[len(name):]), "{:"))
	if len(detail) > 100 {
		detail = detail[:97] + "…"
	}
	if receiver != "" {
		detail = strings.TrimSpace(detail + " · " + receiver)
	}
	kind := kw
	switch kw {
	case "def", "fn", "function", "func":
		kind = "function"
		if receiver != "" || len(m[1]) > 0 && kw == "def" {
			kind = "method"
		}
	case "struct", "union", "object", "class", "impl", "extension", "module":
		kind = "class"
	case "interface", "trait", "protocol":
		kind = "interface"
	case "type":
		// Go's types say what they are after their name.
		switch f := strings.Fields(detail); {
		case len(f) > 0 && f[0] == "struct":
			kind = "class"
		case len(f) > 0 && f[0] == "interface":
			kind = "interface"
		}
	}
	return Symbol{Name: name, Detail: detail, Kind: kind, Depth: columns(m[1]), Owner: receiver, Col: utf8.RuneCountInString(text[:len(text)-len(rest)])}, true
}

func isWordRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// tabWidth is the columns of a tab, as the editor shows it.
const tabWidth = 4

// columns is how wide s is, in columns, with its tabs.
func columns(s string) int {
	col := 0
	for _, r := range s {
		if r == '\t' {
			col += tabWidth - col%tabWidth
		} else {
			col++
		}
	}
	return col
}
