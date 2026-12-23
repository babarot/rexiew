package config

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/babarot/rexiew/internal/editor"
	"github.com/babarot/rexiew/internal/near"
)

// set gives the setting the value v of the file, unless v is wrong: then it
// says why, and s is as it was.
func (d Setting) set(s *Settings, v any) (reason, didYouMean string) {
	switch p := d.field(s).(type) {
	case *bool:
		b, ok := v.(bool)
		if !ok {
			return "must be true or false, not " + show(v), unquoted(v, func(t string) bool { return t == "true" || t == "false" })
		}
		*p = b
	case *int:
		n, ok := v.(int64)
		if !ok {
			return "must be a whole number, not " + show(v), unquoted(v, func(t string) bool {
				n, err := strconv.Atoi(t)
				return err == nil && n >= d.Min
			})
		}
		if n < int64(d.Min) {
			return fmt.Sprintf("must be %d or more, not %d", d.Min, n), ""
		}
		*p = int(n)
	case *string:
		t, ok := v.(string)
		if !ok {
			return "must be text in quotes, not " + show(v), ""
		}
		if d.Kind == Choice && !slices.Contains(d.Values, t) {
			return d.notChoice(t)
		}
		if d.check != nil && t != "" {
			if reason, didYouMean = d.check(t); reason != "" {
				return reason, didYouMean
			}
		}
		*p = t
	}
	return "", ""
}

func (d Setting) notChoice(v string) (reason, didYouMean string) {
	if n, ok := near.Closest(v, d.Values); ok {
		didYouMean = strconv.Quote(n)
	}
	what := "one of " + strings.Join(d.Values, ", ")
	switch d.Name {
	case "theme.light":
		what = "a light theme, " + what
	case "theme.dark":
		what = "a dark theme, " + what
	}
	return fmt.Sprintf("must be %s, not %q", what, v), didYouMean
}

// unquoted is the text v when it would be right without its quotes.
func unquoted(v any, right func(string) bool) string {
	if t, ok := v.(string); ok && right(t) {
		return t
	}
	return ""
}

// show is a value of the file as a message writes it.
func show(v any) string {
	switch v := v.(type) {
	case string:
		return strconv.Quote(v)
	case bool, int64:
		return fmt.Sprint(v)
	case float64:
		s := strconv.FormatFloat(v, 'g', -1, 64)
		if !strings.ContainsAny(s, ".eIN") {
			s += ".0" // 3.0 is no whole number, and must not look like one
		}
		return s
	case []any:
		return "a list"
	case map[string]any:
		return "a table"
	case time.Time:
		return "a date"
	}
	return "a date or a time"
}

// placeholder is {name}. The ${name} of a shell is not one, since the editor
// command is run by a shell.
var placeholder = regexp.MustCompile(`\$?\{[A-Za-z_]+\}`)

// checkPlaceholders finds a name in braces that rexiew does not fill in. The
// program would be given it as it is, and open a file of that name.
func checkPlaceholders(command string, known ...string) (reason, didYouMean string) {
	for _, m := range placeholder.FindAllString(command, -1) {
		if strings.HasPrefix(m, "$") || slices.Contains(known, m) {
			continue
		}
		didYouMean, _ = near.Closest(m, known)
		return fmt.Sprintf("%s is not filled in, only %s", m, strings.Join(known, " and ")), didYouMean
	}
	return "", ""
}

func checkEditor(command string) (reason, didYouMean string) {
	if strings.TrimSpace(command) == "" {
		return "names no program", ""
	}
	if reason, didYouMean = checkPlaceholders(command, "{file}", "{line}"); reason != "" {
		return reason, didYouMean
	}
	if err := editor.Check(command); err != nil {
		return err.Error(), ""
	}
	return "", ""
}

func checkURLOpener(command string) (reason, didYouMean string) {
	if first := strings.Fields(command); len(first) == 0 || strings.Contains(first[0], "{url}") {
		return "names no program before the URL", ""
	}
	return checkPlaceholders(command, "{url}")
}

// hostname is a DNS name (RFC 1035), with no scheme, port or path.
var hostname = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)

func checkHost(host string) (reason, didYouMean string) {
	valid := func(h string) bool { return len(h) <= 253 && hostname.MatchString(h) }
	if valid(host) {
		return "", ""
	}
	// Most often it is the address of the site.
	_, bare, _ := strings.Cut(host, "://")
	if bare == "" {
		bare = host
	}
	bare, _, _ = strings.Cut(bare, "/")
	if valid(bare) {
		didYouMean = strconv.Quote(bare)
	}
	return fmt.Sprintf("must be a host name alone, not %q", host), didYouMean
}
