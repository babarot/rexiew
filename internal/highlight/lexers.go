package highlight

import (
	"strings"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
)

// find is the lexer for a file, by its name or else by the program its
// first line names, or nil.
func find(name, src string) chroma.Lexer {
	if l := lexers.Match(name); l != nil {
		return l
	}
	return called(interpreter(src))
}

// called is the lexer for a language by one of its names, or nil.
func called(lang string) chroma.Lexer {
	if lang == "" {
		return nil
	}
	l := lexers.Get(lang)
	// The one of HTTP reads the body with another lexer that it does not let
	// anyone stop. It is for no kind of file, so only a name made for it would
	// ask for it.
	if l == nil || l.Config().Name == "HTTP" {
		return nil
	}
	return l
}

// interpreter is the program that a script's first line asks for, without
// its version: python for #!/usr/bin/env python3.
func interpreter(src string) string {
	line, _, _ := strings.Cut(src[:min(len(src), 256)], "\n")
	line, ok := strings.CutPrefix(line, "#!")
	if !ok {
		return ""
	}
	for f := range strings.FieldsSeq(line) {
		f = f[strings.LastIndexByte(f, '/')+1:]
		if f == "env" || strings.HasPrefix(f, "-") || strings.Contains(f, "=") {
			continue
		}
		return strings.TrimRight(f, "0123456789.")
	}
	return ""
}
