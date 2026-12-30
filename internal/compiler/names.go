package compiler

import (
	"fmt"
	"go/ast"
	"strings"
	"unicode"

	"github.com/mkusaka/gonapi/internal/verify"
)

// Lower the leading initialism only (URLForID -> urlForID, JSON -> json).
func lowerCamel(name string) string {
	s := []rune(name)
	i := 0
	for i < len(s) && unicode.IsUpper(s[i]) {
		i++
	}
	if i > 1 && i < len(s) && unicode.IsLower(s[i]) {
		i--
	}
	for j := range i {
		s[j] = unicode.ToLower(s[j])
	}
	return string(s)
}

const reserved = " arguments as async await break case catch class const continue debugger default delete do else enum eval export extends false finally for from function if implements import in instanceof interface let new null package private protected public return static super switch this throw true try typeof var void while with yield __proto__ constructor prototype "

func validName(s string) bool {
	return identifier(s) && !strings.Contains(reserved, " "+s+" ")
}

type directive struct{ kind, name string }

func parseDirective(line string) (directive, error) {
	var d directive
	line = strings.TrimSpace(strings.TrimPrefix(line, "//"))
	var rest string
	switch {
	case strings.HasPrefix(line, "napi:"):
		rest = line[len("napi:"):]
	case strings.HasPrefix(line, "gonapi:"):
		rest = line[len("gonapi:"):]
	default:
		return d, nil
	}
	parts := strings.Fields(rest)
	if len(parts) == 0 {
		return d, fmt.Errorf("empty napi directive")
	}
	d.kind = parts[0]
	switch d.kind {
	case "export", "method":
		if len(parts) == 2 {
			d.name = strings.TrimPrefix(parts[1], "name=")
			if !validName(d.name) {
				return d, fmt.Errorf("invalid JavaScript name %q", d.name)
			}
			return d, nil
		}
	case "class", "constructor":
	default:
		return d, fmt.Errorf("unknown napi directive %q", d.kind)
	}
	if len(parts) != 1 {
		return d, fmt.Errorf("unexpected arguments to napi:%s", d.kind)
	}
	return d, nil
}

func annotation(group *ast.CommentGroup) (directive, error) {
	var out directive
	if group == nil {
		return out, nil
	}
	for _, comment := range group.List {
		d, err := parseDirective(comment.Text)
		if err != nil {
			return out, err
		}
		if d.kind != "" {
			if out.kind != "" {
				return out, fmt.Errorf("multiple napi directives on one declaration")
			}
			out = d
		}
	}
	return out, nil
}

func identifier(s string) bool {
	if len(s) == 0 || !verify.IsIdentStart(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !verify.IsIdentContinue(s[i]) {
			return false
		}
	}
	return true
}
