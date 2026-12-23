package config

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2/unstable"
)

func TestEdit(t *testing.T) {
	split, wrap := Change{"diff.view", "split"}, Change{"diff.wrap", false}
	noView := Change{"diff.view", nil}
	for _, tt := range []struct {
		name, src string
		changes   []Change
		want      string
	}{
		{"in place", "[diff]\n  view =  'unified' # both\nwrap = true\n", []Change{split}, "[diff]\n  view =  \"split\" # both\nwrap = true\n"},
		{"two at once", "[diff]\nview = \"unified\"\nwrap = true\n", []Change{split, wrap}, "[diff]\nview = \"split\"\nwrap = false\n"},
		{"below the last of its table", "[diff]\n  wrap = true\n# more\n\n[panes]\n", []Change{split}, "[diff]\n  wrap = true\n  view = \"split\"\n# more\n\n[panes]\n"},
		{"in an empty table", "[ \"diff\" ] # how\n[panes]\n", []Change{split}, "[ \"diff\" ] # how\nview = \"split\"\n[panes]\n"},
		{"below a value of several lines", "[diff]\nx = [\n  1, # one\n]\n", []Change{split}, "[diff]\nx = [\n  1, # one\n]\nview = \"split\"\n"},
		{"a new table", NewFile, []Change{split, wrap}, NewFile + "\n[diff]\nview = \"split\"\nwrap = false\n"},
		{"in no file", "", []Change{split}, "[diff]\nview = \"split\"\n"},
		{"after a blank line", "x = 1\n\n", []Change{split}, "x = 1\n\n[diff]\nview = \"split\"\n"},
		{"after an open end", "# mine", []Change{split}, "# mine\n\n[diff]\nview = \"split\"\n"},
		{"at an open end", "[diff]\nwrap = true", []Change{split}, "[diff]\nwrap = true\nview = \"split\""},
		{"with other line ends", "[diff]\r\nwrap = true\r\n", []Change{split, {"panes.frame", "none"}}, "[diff]\r\nwrap = true\r\nview = \"split\"\r\n\r\n[panes]\r\nframe = \"none\"\r\n"},
		{"after a byte order mark", "\ufeffdiff.wrap = true\n", []Change{split}, "\ufeffdiff.wrap = true\ndiff.view = \"split\"\n"},
		{"dotted", "diff.wrap = true\nx = 1\n[y]\nz = 1\n", []Change{split}, "diff.wrap = true\ndiff.view = \"split\"\nx = 1\n[y]\nz = 1\n"},
		{"a table in it alone", "[diff.other]\nx = 1\n", []Change{split}, "[diff.other]\nx = 1\n\n[diff]\nview = \"split\"\n"},
		{"a table in it before", "[diff.other]\nx = 1\n[diff]\n[z]\n", []Change{split}, "[diff.other]\nx = 1\n[diff]\nview = \"split\"\n[z]\n"},
		{"a name that is the same elsewhere", "[other]\nview = \"x\"\n[diff]\nview = \"unified\"\n", []Change{split}, "[other]\nview = \"x\"\n[diff]\nview = \"split\"\n"},
		{"a wrong value", "[diff]\nview = 3 # ?\n", []Change{split}, "[diff]\nview = \"split\" # ?\n"},
		{"beside a mistake", "[diff]\nwrap = \"no\"\nviwe = 1\n", []Change{split}, "[diff]\nwrap = \"no\"\nviwe = 1\nview = \"split\"\n"},
		{"as it is", "[diff]\nview = '''split'''\n", []Change{split}, "[diff]\nview = '''split'''\n"},
		{"the default where it is not", "[diff]\n", []Change{{"diff.wrap", true}}, "[diff]\n"},
		{"the default where it is", "[diff]\nwrap = false # hm\n", []Change{{"diff.wrap", true}}, "[diff]\nwrap = true # hm\n"},
		{"no number", "x = nan\ny = 2026-12-23\n", []Change{{"file_list.width", 20}}, "x = nan\ny = 2026-12-23\n\n[file_list]\nwidth = 20\n"},

		{"in braces", "diff = { wrap = true, signs = true } # one\n", []Change{split}, "diff = { wrap = true, signs = true, view = \"split\" } # one\n"},
		{"in braces, in place", "diff = {view=\"unified\",wrap=true}\n", []Change{split}, "diff = {view=\"split\",wrap=true}\n"},
		{"in empty braces", "diff = {}\n", []Change{split}, "diff = { view = \"split\" }\n"},
		{"in braces over lines", "diff = {\n  wrap = true, # w\n}\n", []Change{split}, "diff = {\n  wrap = true, view = \"split\", # w\n}\n"},

		{"out", "[diff]\nview = \"split\"\nwrap = false\n", []Change{noView}, "[diff]\nwrap = false\n"},
		{"out, the comment stays", "[diff]\n  # above\n  view = \"split\"   # beside\nwrap = false\n", []Change{noView}, "[diff]\n  # above\n  # beside\nwrap = false\n"},
		{"out at an open end", "[diff]\nview = \"split\"", []Change{noView}, "[diff]\n"},
		{"out, dotted", "diff.view = \"split\"\nx = 1\n", []Change{noView}, "x = 1\n"},
		{"out where it is not", "x = 1", []Change{noView}, "x = 1"},
		{"out of braces, first", "diff = { view = \"split\", wrap = true }", []Change{noView}, "diff = { wrap = true }"},
		{"out of braces, last", "diff = { wrap = true, view = \"split\" }", []Change{noView}, "diff = { wrap = true  }"},
		{"out of braces, alone", "diff = { view = \"split\" }", []Change{noView}, "diff = {  }"},
		{"out of braces, alone with a comma", "diff = { view = \"split\", }", []Change{noView}, "diff = { }"},
		{"out of braces, with comments", "diff = {\n  wrap = true # w, w\n  , view = \"split\" # v\n}\n", []Change{noView}, "diff = {\n  wrap = true # w, w\n    # v\n}\n"},
		{"out of braces, a comma after a comment", "diff = {\n  view = \"split\" # v, v\n  , wrap = true\n}\n", []Change{noView}, "diff = {\n   # v, v\n   wrap = true\n}\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := edit([]byte(tt.src), tt.changes)
			if err != nil || string(got) != tt.want {
				t.Errorf("got %v\n%s\nwant\n%s", err, got, tt.want)
			}
		})
	}
}

// Where the file has something that is not one value, only its author can say
// what is to become of it.
func TestEditRefuses(t *testing.T) {
	for _, src := range []string{
		"diff = 1", "[[diff]]\nview = \"split\"", "[diff.view]", "[[diff.view]]\nx = 1", "diff.view.x = 1", "diff = { view.x = 1 }",
		"[diff]\nview = [\n1, # one\n]", "[diff]\nview = {}", "diff = [1]",
	} {
		for _, v := range []any{"split", "unified", nil} {
			if got, err := edit([]byte(src), []Change{{"diff.view", v}}); err == nil || !strings.HasPrefix(err.Error(), "diff.view cannot be put into it") {
				t.Errorf("to %v, %q becomes %q, %v", v, src, got, err)
			}
		}
	}
	for want, c := range map[string]Change{
		"keys.send: not a setting that can be saved": {"keys.send", "x"},
		"diff.wrap: must be true or false, not 1":    {"diff.wrap", 1},
		"file_list.width: must be 16 or more, not 0": {"file_list.width", 0},
	} {
		if got, err := edit(nil, []Change{c}); err == nil || err.Error() != want || got != nil {
			t.Errorf("%+v gives %q, %v", c, got, err)
		}
	}
	if _, err := edit([]byte("[diff"), []Change{{"diff.wrap", false}}); !errors.Is(err, ErrNotTOML) {
		t.Errorf("a file that is not TOML gives %v", err)
	}
}

// keepsTheRest checks one change of a file: that it is made, that no other
// setting is changed, and that every line and comment stays but for those of
// the value.
func keepsTheRest(t *testing.T, src string, c Change) {
	t.Helper()
	d, _ := Find(c.Name)
	out, err := edit([]byte(src), []Change{c})
	if err != nil {
		if out != nil {
			t.Errorf("with the error %v there is a file", err)
		}
		if strings.Contains(err.Error(), "does not fit") {
			t.Errorf("%s to %v: %v\n%s", c.Name, c.Value, err, src)
		}
		return
	}
	got := string(out)
	fail := func(format string, args ...any) {
		t.Helper()
		t.Errorf("%s to %v: %s\n%s\n---\n%s", c.Name, c.Value, fmt.Sprintf(format, args...), src, got)
	}
	was, is := Parse([]byte(src)), Parse(out)
	want := c.Value
	if want == nil {
		want = d.Get(Default())
	}
	if d.Get(is.Settings) != want {
		fail("it is %v", d.Get(is.Settings))
	}
	for _, other := range All() {
		if other.Name != d.Name && other.Get(is.Settings) != other.Get(was.Settings) {
			fail("%s is now %v", other.Name, other.Get(is.Settings))
		}
	}
	if a, b := comments(src), comments(got); !slices.Equal(a, b) {
		fail("the comments were %q and are %q", a, b)
	}

	// What is not the same at both ends is what was changed.
	before, after := strings.Split(strings.TrimPrefix(src, "\ufeff"), "\n"), strings.Split(strings.TrimPrefix(got, "\ufeff"), "\n")
	for len(before) > 0 && len(after) > 0 && before[0] == after[0] {
		before, after = before[1:], after[1:]
	}
	for len(before) > 0 && len(after) > 0 && before[len(before)-1] == after[len(after)-1] {
		before, after = before[:len(before)-1], after[:len(after)-1]
	}
	lines := 1
	if s, ok := d.find([]byte(strings.TrimPrefix(src, "\ufeff"))); ok && s.found {
		raw := strings.TrimPrefix(src, "\ufeff")[s.entry.start:s.entry.end]
		lines += strings.Count(raw, "\n")
		if s.braces {
			lines++ // the comma can be on another
			if c.Value == nil {
				return // and comments between the two
			}
		}
	}
	if len(before) > lines {
		fail("the lines %q became %q", before, after)
	}
	// Doing it again changes nothing.
	if again, err := edit(out, []Change{c}); err != nil || string(again) != got {
		fail("again it is %v\n%s", err, again)
	}
}

func comments(src string) []string {
	var out []string
	parser := unstable.Parser{KeepComments: true}
	parser.Reset([]byte(strings.TrimPrefix(src, "\ufeff")))
	var walk func(n *unstable.Node)
	walk = func(n *unstable.Node) {
		for ; n != nil; n = n.Next() {
			if n.Kind == unstable.Comment {
				out = append(out, strings.TrimRight(string(n.Data), "\r"))
			}
			if n.Child() != nil {
				walk(n.Child())
			}
		}
	}
	for parser.NextExpression() {
		walk(parser.Expression())
	}
	slices.Sort(out)
	return out
}

func anyChange(r *rand.Rand) Change {
	all := All()
	d := all[r.IntN(len(all))]
	c := Change{Name: d.Name}
	if r.IntN(4) == 0 {
		return c
	}
	switch d.Kind {
	case Choice:
		c.Value = d.Values[r.IntN(len(d.Values))]
	case Bool:
		c.Value = r.IntN(2) == 0
	case Int:
		c.Value = d.Min + r.IntN(50)
	case Text:
		c.Value = map[string]string{"open.editor": `sh -c 'vi "$REXIEW_FILE"'`, "open.url": "open {url}", "agent.review_prefix": "a # b\n\"c\""}[d.Name]
		if c.Value == "" {
			c.Value = "git.example.com"
		}
	}
	return c
}

// anyFile is a config file as people write them, in many ways.
func anyFile(r *rand.Rand) string {
	one := func(of ...string) string { return of[r.IntN(len(of))] }
	nl := one("\n", "\n", "\r\n")
	var b strings.Builder
	b.WriteString(one("", "\ufeff", "#:schema x"+nl, nl+nl))
	junk := func() string {
		return one("", "", nl, "# a [diff] view = 1"+nl, "  "+nl, "\t# "+one("wrap = true", "日本語", "\"")+nl)
	}
	entry := func(key string, d Setting) string {
		c := anyChange(r)
		v := literal(d.Get(Default()))
		if o, _ := Find(c.Name); o.Kind == d.Kind && d.Kind != Choice && c.Value != nil {
			v = literal(c.Value)
		}
		return one("", "", "  ", "\t") + key + one(" = ", "=", " =  ") + one(v, v, v, v, "3", "\"\"\"a\n# b\"\"\"", "[1, # c\n2]") + one("", "", " # it's", "   #x")
	}
	tables := slices.DeleteFunc(Tables(), func(t Table) bool { return strings.HasPrefix(t.Name, "keys") })
	r.Shuffle(len(tables), func(i, j int) { tables[i], tables[j] = tables[j], tables[i] })
	var dotted, headed strings.Builder
	for _, table := range tables {
		of := settingsOf(table.Name)
		r.Shuffle(len(of), func(i, j int) { of[i], of[j] = of[j], of[i] })
		of = of[:r.IntN(len(of)+1)]
		if len(of) == 0 && r.IntN(3) > 0 {
			continue
		}
		way := r.IntN(6)
		if way == 0 { // in braces
			dotted.WriteString(junk() + table.Name + " = {")
			for i, d := range of {
				if i > 0 {
					dotted.WriteString(one(",", ", ", " # y, z"+nl+",", ", # y"+nl))
				}
				_, key := d.split()
				dotted.WriteString(one("", " ") + key + " = " + literal(d.Get(Default())))
			}
			dotted.WriteString(one("", " ", nl) + "}" + one("", " # after") + nl)
			continue
		}
		if way > 1 {
			headed.WriteString(junk() + one("", " ") + one("[", "[ ") + table.Name + "]" + one("", " # head") + nl)
		}
		for _, d := range of {
			_, key := d.split()
			if way == 1 {
				dotted.WriteString(junk() + entry(d.Name, d) + nl)
			} else {
				headed.WriteString(junk() + entry(one(key, `"`+key+`"`), d) + nl)
			}
		}
		if way > 1 {
			headed.WriteString(one("", "", "unknown = nan"+nl, "sub.x = [ # in"+nl+"1]"+nl) + junk())
		}
	}
	return strings.TrimSuffix(b.String()+dotted.String()+headed.String(), one("", "", nl))
}

func TestEditAnyFile(t *testing.T) {
	n := 0
	for seed := range uint64(500) {
		r := rand.New(rand.NewPCG(seed, 1))
		src := anyFile(r)
		if _, err := decode([]byte(strings.TrimPrefix(src, "\ufeff"))); err != nil {
			t.Fatalf("seed %d makes a file that is not TOML: %v\n%s", seed, err, src)
		}
		c := anyChange(r)
		if _, err := edit([]byte(src), []Change{c}); err == nil {
			n++
		} else if !strings.Contains(err.Error(), "cannot be put into it") {
			t.Errorf("seed %d: %v\n%+v\n%s", seed, err, c, src)
		}
		keepsTheRest(t, src, c)
		if t.Failed() {
			t.Fatalf("this was seed %d", seed)
		}
	}
	if n < 400 {
		t.Errorf("only %d changes were made", n)
	}
}

func FuzzEdit(f *testing.F) {
	f.Add(defaults, uint64(1))
	f.Add("diff = { wrap = true, # c\n view = \"split\" }", uint64(2))
	f.Add("[diff.x]\n[diff]\nview = '''\nx'''\r\n[[panes]]", uint64(3))
	f.Fuzz(func(t *testing.T, src string, seed uint64) {
		keepsTheRest(t, src, anyChange(rand.New(rand.NewPCG(seed, 2))))
	})
}
