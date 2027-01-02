package config

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/gittest"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// defaults is a file with every setting at its default.
const defaults = `#:schema https://example.com/config.schema.json

[theme]
mode = "auto"
light = "latte"
dark = "mocha"

[diff]
view = "unified"
files = "one"
wrap = true
signs = true
scrolloff = 3
sent_comments = true

[panes]
frame = "rounded"

[file_list]
position = "right"
# width = 30

[pr_info]
position = "right"

[start]
scope = "uncommitted"
markdown = "source"

[agent]
review_prefix = "These are review comments on your changes. Answer the questions, and change only what a comment asks for."
focus_after_send = true
submit_after_send = false

[open]
editor = ""
url = ""

[forge]
github = ""
gitlab = ""

[release]
check = true

[keys]
down = ["j", "down"]
up = ["k", "up"]
send = ["s"]
"send-to" = ["S"]
copy = ["y"]
settings = [","]
"quit-discard" = ["Q"]
"next-file" = ["f"]
"prev-file" = ["F"]
split = ["|"]
wrap = ["w"]
rendered = ["m"]
"list-position" = ["p"]
"list-hide" = ["z"]
"list-grow" = ["<"]
"list-shrink" = [">"]
"tab-changes" = ["1"]
"tab-all-files" = ["2"]
"tab-pr" = ["3"]
"scope-next" = ["shift+tab"]
"page-up" = ["pgup"]
"page-down" = ["pgdown"]
"half-up" = ["ctrl+u"]
"half-down" = ["ctrl+d"]
comments = ["C"]
search = ["/"]
refresh = ["r"]
"open-pr" = ["o"]
"base-pick" = ["B"]
"commit-pick" = ["G"]
"whats-new" = ["w"]

[keys.diff]
comment = ["c"]
edit = ["e"]
delete = ["d"]
"next-change" = ["]"]
"prev-change" = ["["]
"next-comment" = ["n"]
"prev-comment" = ["N"]
"goto-line" = [":"]
find = ["ctrl+f"]
select = ["v"]
"select-down" = ["space"]
"scroll-left" = ["h", "left"]
"scroll-right" = ["l", "right"]
fold-file = ["x"]
fold-files = ["Z"]

[keys.list]
fold = ["h", "left"]
unfold = ["l", "right"]
`

func TestDefaults(t *testing.T) {
	want := []string{
		"theme.mode=auto", "theme.light=latte", "theme.dark=mocha",
		"diff.view=unified", "diff.files=one", "diff.wrap=true", "diff.signs=true", "diff.scrolloff=3", "diff.sent_comments=true",
		"panes.frame=rounded",
		"file_list.position=right", "file_list.width=0",
		"pr_info.position=right",
		"start.scope=uncommitted", "start.markdown=source",
		"agent.review_prefix=These are review comments on your changes. Answer the questions, and change only what a comment asks for.", "agent.focus_after_send=true", "agent.submit_after_send=false",
		"open.editor=", "open.url=",
		"forge.github=", "forge.gitlab=",
		"release.check=true",
	}
	var got []string
	for _, d := range All() {
		got = append(got, fmt.Sprintf("%s=%v", d.Name, d.Get(Default())))
	}
	if !slices.Equal(got, want) {
		t.Errorf("the defaults are\n%q, want\n%q", got, want)
	}

	f := Parse([]byte(defaults))
	if len(f.Problems) > 0 || !reflect.DeepEqual(f.Settings, Default()) {
		t.Errorf("a file with the defaults gives %+v, %+v", f.Settings, f.Problems)
	}
	for _, d := range slices.Concat(names(), keyNames()) {
		table, key := cutLast(d)
		if _, body, _ := strings.Cut(defaults, "\n["+table+"]"); !strings.Contains(strings.ReplaceAll(body, `"`, ""), "\n"+key+" = ") && d != "file_list.width" {
			t.Errorf("%s is not in the file with the defaults", d)
		}
	}
}

func TestValues(t *testing.T) {
	want := map[string][]string{
		"theme.mode":         {"auto", "light", "dark"},
		"theme.light":        {"latte", "github-light", "tokyonight-day", "gruvbox-light", "terminal"},
		"theme.dark":         {"mocha", "github-dark", "tokyonight", "gruvbox-dark", "terminal", "nord"},
		"diff.view":          {"unified", "split"},
		"diff.files":         {"one", "all"},
		"panes.frame":        {"none", "rounded", "square"},
		"file_list.position": {"right", "left", "top", "bottom"},
		"pr_info.position":   {"right", "left", "top", "bottom"},
		"start.scope":        {"uncommitted", "branch", "last-turn"},
		"start.markdown":     {"source", "rendered"},
	}
	for _, d := range All() {
		if !slices.Equal(d.Values, want[d.Name]) {
			t.Errorf("%s takes %q, want %q", d.Name, d.Values, want[d.Name])
		}
		for _, v := range d.Values {
			table, key := cutLast(d.Name)
			f := Parse(fmt.Appendf(nil, "[%s]\n%s = %q\n", table, key, v))
			if len(f.Problems) > 0 || d.Get(f.Settings) != v {
				t.Errorf("%s = %q reads as %v, %v", d.Name, v, d.Get(f.Settings), f.Problems)
			}
		}
	}
}

// The table and Settings have the same settings, each with a field of its own
// and a table that is told.
func TestTableIsWhole(t *testing.T) {
	s := Default()
	fields := map[any]string{}
	for _, d := range All() {
		p := d.field(&s)
		if fields[p] != "" {
			t.Errorf("%s and %s are one field", d.Name, fields[p])
		}
		fields[p] = d.Name
		want := map[Kind]string{Choice: "*string", Text: "*string", Bool: "*bool", Int: "*int"}[d.Kind]
		if got := fmt.Sprintf("%T", p); got != want {
			t.Errorf("%s is kept in a %s, want %s", d.Name, got, want)
		}
		if d.Does == "" || strings.Contains(d.Does, "\n") {
			t.Errorf("%s has the description %q", d.Name, d.Does)
		}
	}
	n := 0
	for part := range reflect.TypeFor[Settings]().Fields() {
		if part.Name != "Keys" {
			n += part.Type.NumField()
		}
	}
	if n != len(fields) {
		t.Errorf("Settings has %d fields, the table %d", n, len(fields))
	}

	var tables, told []string
	for _, d := range slices.Concat(names(), keyNames()) {
		if table, _ := cutLast(d); !slices.Contains(tables, table) {
			tables = append(tables, table)
		}
	}
	for _, table := range Tables() {
		told = append(told, table.Name)
	}
	if !slices.Equal(tables, told) {
		t.Errorf("the settings are in the tables %q, and told are %q", tables, told)
	}
}

func names() []string {
	var out []string
	for _, d := range All() {
		out = append(out, d.Name)
	}
	return out
}

func keyNames() []string {
	var out []string
	for _, d := range keymap.Defs() {
		out = append(out, d.Name())
	}
	return out
}

func cutLast(name string) (table, key string) {
	i := strings.LastIndex(name, ".")
	return name[:i], name[i+1:]
}

func TestProblems(t *testing.T) {
	for _, tt := range []struct {
		name, src string
		want      []string // line:column:width message
	}{
		{"a choice", "[diff]\nview = \"spilt\"", []string{`2:8:7 diff.view: must be one of unified, split, not "spilt"; did you mean "split"?`}},
		{"nothing like it", "[diff]\nview = \"both\"", []string{`2:8:6 diff.view: must be one of unified, split, not "both"`}},
		{"a dark theme as the light one", "[theme]\nlight = \"nord\"", []string{`2:9:6 theme.light: must be a light theme, one of latte, github-light, tokyonight-day, gruvbox-light, terminal, not "nord"`}},
		{"a light theme as the dark one", "[theme]\ndark = \"latte\"", []string{`2:8:7 theme.dark: must be a dark theme, one of mocha, github-dark, tokyonight, gruvbox-dark, terminal, nord, not "latte"`}},
		{"text for a switch", "[diff]\nwrap = \"false\"", []string{`2:8:7 diff.wrap: must be true or false, not "false"; did you mean false?`}},
		{"text for a number", "[diff]\nscrolloff = \"5\"", []string{`2:13:3 diff.scrolloff: must be a whole number, not "5"; did you mean 5?`}},
		{"no whole number", "[diff]\nscrolloff = 3.0", []string{`2:13:3 diff.scrolloff: must be a whole number, not 3.0`}},
		{"below zero", "[diff]\nscrolloff = -1", []string{`2:13:2 diff.scrolloff: must be 0 or more, not -1`}},
		{"too narrow", "[file_list]\nwidth = 15", []string{`2:9:2 file_list.width: must be 16 or more, not 15`}},
		{"zero is not left out", "[file_list]\nwidth = 0", []string{`2:9:1 file_list.width: must be 16 or more, not 0`}},
		{"a number for text", "[open]\neditor = 1", []string{`2:10:1 open.editor: must be text in quotes, not 1`}},
		{"other values", "[diff]\nview = [1]\nwrap = 2026-12-23\nsigns = {a = 1}", []string{
			`2:1:4 diff.view: must be text in quotes, not a list`,
			`3:8:10 diff.wrap: must be true or false, not a date or a time`,
			`4:9:1 diff.signs: must be true or false, not a table`}},

		{"a placeholder", "[open]\neditor = \"code {fil}\"", []string{`2:10:12 open.editor: {fil} is not filled in, only {file} and {line}; did you mean {file}?`}},
		{"no program", "[open]\neditor = \" \"\nurl = \"{url}\"", []string{`2:10:3 open.editor: names no program`, `3:7:7 open.url: names no program before the URL`}},
		{"a placeholder right after another", "[open]\neditor = \"vi {file}{lnie} ${X}\"", []string{`2:10:22 open.editor: {lnie} is not filled in, only {file} and {line}; did you mean {line}?`}},
		{"a file read as code", "[open]\neditor = 'sh -c \"vi {file}\"'", []string{`2:10:19 open.editor: {file} works alone or as "{file}:{line}" only, as the name of a file can run as code elsewhere: inside of '…' use "$REXIEW_FILE" and "$REXIEW_LINE"`}},
		{"a program that runs files", "[open]\neditor = \"xdg-open\"", []string{`2:10:10 open.editor: xdg-open is no editor, and can run the file: name the editor itself`}},
		{"after a byte order mark", "\ufeffdiff.wrap = 1", []string{`1:13:1 diff.wrap: must be true or false, not 1`}},
		{"the file in the URL command", "[open]\nurl = \"open {file}\"", []string{`2:7:13 open.url: {file} is not filled in, only {url}`}},
		{"an address for a host", "[forge]\ngithub = \"https://ghe.example.com/\"", []string{`2:10:26 forge.github: must be a host name alone, not "https://ghe.example.com/"; did you mean "ghe.example.com"?`}},
		{"no host", "[forge]\ngitlab = \"a_b\"", []string{`2:10:5 forge.gitlab: must be a host name alone, not "a_b"`}},

		{"a setting that is none", "[diff]\nsign = true", []string{`2:1:4 diff.sign: not a setting; did you mean diff.signs?`}},
		{"in another table", "[panes]\nwrap = true", []string{`2:1:4 panes.wrap: not a setting; did you mean diff.wrap?`}},
		{"in no table", "wrap = true", []string{`1:1:4 wrap: not a setting; did you mean diff.wrap?`}},
		{"a table that is none", "[file-list]\nwidth = 20", []string{`1:2:9 file-list: not a setting; did you mean file_list?`}},
		{"a value for a table", "theme = \"mocha\"", []string{`1:9:7 theme: must be a table of settings, not "mocha"`}},
		{"a list of tables", "[[diff]]\nwrap = false", []string{`1:3:4 diff: must be a table of settings, not a list`}},
		{"a strange name", "[diff]\n\"a b\\u001b\" = 1", []string{`2:1:11 diff."a b\x1b": not a setting`}},
		{"dotted", "diff.view = \"x\"", []string{`1:13:3 diff.view: must be one of unified, split, not "x"`}},
		{"inline", "diff = { wrap = true, view = \"x\" }", []string{`1:30:3 diff.view: must be one of unified, split, not "x"`}},

		{"a key", "[keys]\nsend = [\"x\", \"ctrl-s\"]", []string{`2:14:8 keys.send: "ctrl-s" is not how the key is written; did you mean "ctrl+s"?`}},
		{"a number for a key", "[keys]\n\"tab-pr\" = [4]", []string{`2:13:1 keys.tab-pr: must be a key in quotes, not 4; did you mean "4"?`}},
		{"no list", "[keys]\nsend = true", []string{`2:8:4 keys.send: must be a list of keys, not true`}},
		{"an action", "[keys.diff]\ncoment = [\"x\"]", []string{`2:1:6 keys.diff.coment: not an action; did you mean keys.diff.comment?`}},
		{"no table of keys", "[keys.dif]\ncomment = [\"x\"]", []string{`1:7:3 keys.dif: not a table of keys, only keys.diff and keys.list are; did you mean keys.diff?`}},
		{"a table for an action", "[keys.send]\na = 1", []string{`1:7:4 keys.send: must be a list of keys, not a table`}},
		{"keys for a table", "[keys]\nlist = [\"x\"]", []string{`2:1:4 keys.list: must be a table of keys, not a list`}},
		{"no keys", "keys = 1", []string{`1:8:1 keys: must be a table of keys, not 1`}},
		{"a key that is taken", "[keys.diff]\nedit = [\"c\"]", []string{
			`2:9:3 keys.diff.comment: its key is taken in the same table: "c" is also keys.diff.edit`,
			`2:9:3 keys.diff.edit: its key is taken in the same table: "c" is also keys.diff.comment`}},
		{"a hidden key", "[keys.diff]\ncomment = [\"x\", \"j\"]", []string{`2:17:3 warning: keys.down: "j" does keys.diff.comment in the diff, which reads its own keys first`}},
		{"a key that gets hidden", "[keys]\nwrap = [\"h\"]", []string{
			`2:9:3 warning: keys.wrap: "h" does keys.diff.scroll-left in the diff, which reads its own keys first`,
			`2:9:3 warning: keys.wrap: "h" does keys.list.fold in the list of files, which reads its own keys first`}},

		{"in the order of the file", "[panes]\nframe = 1\n[diff]\nwrap = 1\nview = 1", []string{
			`2:9:1 panes.frame: must be text in quotes, not 1`,
			`4:8:1 diff.wrap: must be true or false, not 1`,
			`5:8:1 diff.view: must be text in quotes, not 1`}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := Parse([]byte(tt.src))
			var got []string
			warnings := 0
			for _, p := range f.Problems {
				m := p.Message()
				if p.Warning {
					m = "warning: " + m
					warnings++
				}
				got = append(got, fmt.Sprintf("%d:%d:%d %s", p.Line, p.Column, p.Width, m))
				if p.Line == 0 {
					continue
				}
				if want := strings.Split(strings.TrimPrefix(tt.src, "\ufeff"), "\n")[p.Line-1]; p.Source != want {
					t.Errorf("the line is %q, want %q", p.Source, want)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
			if n := f.Problems.Errors(); n != len(f.Problems)-warnings {
				t.Errorf("Errors() = %d", n)
			}
			if warnings == 0 && !reflect.DeepEqual(f.Settings, Default()) {
				t.Errorf("a setting with a mistake was used: %+v", f.Settings)
			}
		})
	}
}

// A mistake takes nothing else of the file with it.
func TestTheRestIsUsed(t *testing.T) {
	f := Parse([]byte(`
nonsense = 1
[diff]
view = "split"
wrap = "no"
scrolloff = 0
[file_list]
width = 16
[open]
editor = "FOO=${BAR} code -g {file}:{line}"
url = "open -a Safari {url}"
[forge]
github = "ghe.example.com"
[keys]
send = "x"
copy = ["q"]
refresh = []
`))
	want := Default()
	want.Diff.View, want.Diff.ScrollOff, want.FileList.Width = ViewSplit, 0, 16
	want.Open = Open{Editor: "FOO=${BAR} code -g {file}:{line}", URL: "open -a Safari {url}"}
	want.Forge.GitHub = "ghe.example.com"
	want.Keys = f.Settings.Keys
	if !reflect.DeepEqual(f.Settings, want) {
		t.Errorf("got %+v, want %+v", f.Settings, want)
	}
	for a, keys := range map[keymap.Action]string{keymap.Send: "x", keymap.Copy: "y", keymap.Refresh: ""} {
		if got := strings.Join(f.Settings.Keys.Bound(a), " "); got != keys {
			t.Errorf("%s has the keys %q, want %q", a, got, keys)
		}
	}
	if n := f.Problems.Errors(); n != 3 {
		t.Errorf("%d errors, want 3: %v", n, f.Problems)
	}
}

func TestNotTOML(t *testing.T) {
	for _, tt := range []struct {
		src  string
		line int
	}{
		{"[diff]\nview = \"split\"\nwrap = \n", 3},
		{"[diff]\nview = \"split\"\nview = \"unified\"\n", 3},
		{"[diff\n", 1},
		{"\xff = 1\n", 1},
	} {
		f := Parse([]byte(tt.src))
		if len(f.Problems) != 1 || f.Problems.Errors() != 1 || !reflect.DeepEqual(f.Settings, Default()) {
			t.Errorf("Parse(%q) = %+v", tt.src, f)
			continue
		}
		p := f.Problems[0]
		if p.Line != tt.line || p.Column == 0 || p.Setting != "" || !strings.HasPrefix(p.Reason, "not TOML") {
			t.Errorf("Parse(%q) has the problem %+v, want it on line %d", tt.src, p, tt.line)
		}
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	file := func(name string) string { return filepath.Join(dir, name) }
	for _, err := range []error{
		os.WriteFile(file("good"), []byte("diff.wrap = false\r\n"), 0o600),
		os.WriteFile(file("closed"), nil, 0),
		os.WriteFile(file("large"), make([]byte, maxBytes+1), 0o600),
		os.Symlink(file("good"), file("link")),
		os.Symlink(file("gone"), file("broken")),
		pipe(file("pipe")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		name    string
		missing bool
		problem string
		wrap    bool
	}{
		{"good", false, "", false},
		{"link", false, "", false},
		{"nothing", true, "", true},
		{"nothing/here", true, "", true},
		{"broken", false, "it is a link to a file that is not there", true},
		{"closed", false, "permission denied", true},
		{".", false, "it is a directory", true},
		{"pipe", false, "it is not a regular file", true},
		{"large", false, "it is too large", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			switch tt.name {
			case "closed":
				gittest.NeedsModes(t)
			case "pipe":
				if runtime.GOOS == "windows" {
					t.Skip("there are no named pipes among the files")
				}
			}
			f := Load(file(tt.name))
			if f.Missing != tt.missing || f.Settings.Diff.Wrap != tt.wrap {
				t.Errorf("got %+v", f)
			}
			if tt.problem == "" && len(f.Problems) == 0 {
				return
			}
			if len(f.Problems) != 1 || tt.problem == "" || !strings.HasSuffix(f.Problems[0].Message(), tt.problem) || f.Problems[0].Line != 0 {
				t.Errorf("got the problems %+v, want %q", f.Problems, tt.problem)
			}
		})
	}
}

// Whatever is in the file, reading it ends with settings that can be used.
func FuzzParse(f *testing.F) {
	f.Add(defaults)
	f.Add("[keys]\ndown = [\"w\"]\nwrap = [\"j\"]\n[keys.diff]\nedit = [\"c\"]\nfind = [\"e\"]")
	f.Add("a.b.c = [[1, {x = 2}], \"\"\"\nx\"\"\"]\n[[keys]]\n[keys.diff.x]")
	f.Fuzz(func(t *testing.T, src string) {
		got := Parse([]byte(src))
		for _, d := range All() {
			if v := fmt.Sprint(d.Get(got.Settings)); d.Kind == Choice && !slices.Contains(d.Values, v) {
				t.Errorf("%s is %v", d.Name, v)
			}
		}
		for _, p := range got.Problems {
			if p.Reason == "" || p.Line < 0 || p.Column < 0 {
				t.Errorf("a problem without a reason or outside the file: %+v", p)
			}
		}
	})
}
