package config

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/babarot/rexiew/internal/tui/keymap"
)

func TestShow(t *testing.T) {
	if got := Show(Default(), true); got != "" {
		t.Errorf("the defaults differ from the defaults by\n%s", got)
	}
	src := `[diff]
view = "split"
scrolloff = 0

[file_list]
width = 30

[open]
editor = 'code -g "{file}:{line}"'

[agent]
review_prefix = "a 'b' \"c\"\n\u202E"

[keys]
send = ["x", "ctrl+s"]
refresh = []
`
	f := Parse([]byte(src))
	if len(f.Problems) > 0 {
		t.Fatal(f.Problems)
	}
	// In the order of the tables, whatever that of the file was.
	want := `[diff]
view = "split"
scrolloff = 0

[file_list]
width = 30

[agent]
review_prefix = "a 'b' \"c\"\n\u202E"

[open]
editor = 'code -g "{file}:{line}"'

[keys]
send = ["x", "ctrl+s"]
refresh = []
`
	if got := Show(f.Settings, true); got != want {
		t.Errorf("only what changed is\n%s\nwant\n%s", got, want)
	}
	for _, only := range []bool{true, false} {
		if again := Parse([]byte(Show(f.Settings, only))); len(again.Problems) > 0 || !reflect.DeepEqual(again.Settings, f.Settings) {
			t.Errorf("what is shown reads as %+v, %v", again.Settings, again.Problems)
		}
	}
	all := Show(Default(), false)
	for _, name := range slices.Concat(names(), keyNames()) {
		table, key := cutLast(name)
		_, body, _ := strings.Cut("\n"+all, "\n["+table+"]\n")
		body, _, _ = strings.Cut(body, "\n[")
		if strings.Contains("\n"+body, "\n"+key+" = ") == (name == "file_list.width") {
			t.Errorf("%s is wrong in\n%s", name, all)
		}
	}
}

// Whatever text a setting has, it is written so that it reads as the same, and
// nothing in it does anything to a terminal.
func FuzzQuoted(f *testing.F) {
	for _, s := range []string{"", `a"b`, `it's "so"`, "\\", "\x00\x1b[31m\x7f", "\u202e\U000e0001", "'''\r\n\t"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if !utf8.ValidString(s) {
			return
		}
		q := quoted(s)
		if got := decodeValue([]byte(q)); got != s {
			t.Errorf("%q is written as %s, which reads as %q", s, q, got)
		}
		if strings.ContainsAny(q, "\x1b\n\r\x7f\u202e") {
			t.Errorf("%q is written as %q", s, q)
		}
	})
}

func TestReference(t *testing.T) {
	all, err := Reference("")
	if err != nil {
		t.Fatal(err)
	}
	// It is a config file with the defaults.
	if f := Parse([]byte(all)); len(f.Problems) > 0 || !reflect.DeepEqual(f.Settings, Default()) {
		t.Errorf("it reads as %+v, %v", f.Settings, f.Problems)
	}
	unwrapped := strings.ReplaceAll(all, "\n# ", " ")
	for _, d := range All() {
		if !strings.Contains(unwrapped, d.Does) {
			t.Errorf("%s is not told of", d.Name)
		}
		for _, v := range d.Values {
			if !strings.Contains(unwrapped, v) {
				t.Errorf("%s: %s is not told of", d.Name, v)
			}
		}
	}
	for l := range strings.Lines(all) {
		if strings.HasPrefix(l, "#") && len(l) > 80 {
			t.Errorf("too long: %s", l)
		}
	}

	for name, want := range map[string]string{
		"diff.wrap":       "[diff]\n# Wrap long lines; without it they are cut and scroll sideways.\nwrap = true\n",
		"file_list.width": "[file_list]\n# The columns of the list on the left or right, until you resize it. Left out,\n# it is 22% of the screen, 24 at least and 40 at most. A whole number, 16 or\n# more.\n# width = 16\n",
		"keys.diff.find":  "[keys.diff]\nfind = [\"ctrl+f\"]  # find in this file\n",
		"release":         "# New versions of rexiew.\n[release]\n# Ask GitHub once a day whether there is a new version.\ncheck = true\n",
	} {
		if got, err := Reference(name); got != want || err != nil {
			t.Errorf("of %s it is\n%s%v\nwant\n%s", name, got, err, want)
		}
	}
	// The keys of the panes are keys too.
	if got, _ := Reference("keys"); !strings.Contains(got, "\n[keys.list]\n") || strings.Contains(got, "[release]") {
		t.Errorf("of the keys it is\n%s", got)
	}
	for name, want := range map[string]string{
		"dif":            "dif: not a setting; did you mean diff?",
		"diff.warp":      "diff.warp: not a setting; did you mean diff.wrap?",
		"wrap":           "wrap: not a setting; did you mean diff.wrap?",
		"keys.diff.fnd":  "keys.diff.fnd: not a setting; did you mean keys.diff.find?",
		"nothing.at.all": "nothing.at.all: not a setting",
	} {
		if got, err := Reference(name); got != "" || err == nil || err.Error() != want {
			t.Errorf("of %s it is %q, %v", name, got, err)
		}
	}
}

var update = flag.Bool("update", false, "rewrite docs/config.schema.json")

func TestSchemaFile(t *testing.T) {
	const path = "../../docs/config.schema.json"
	// The URL is that of a file of the release, which has the name it has here.
	release, err := os.ReadFile("../../.goreleaser.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(SchemaURL, "/"+filepath.Base(path)) || strings.Count(string(release), "- glob: "+strings.TrimPrefix(path, "../../")+"\n") != 2 {
		t.Errorf("the config file names the schema %s, and no release has %s, or not in its checksums", SchemaURL, path)
	}
	if *update {
		if err := os.WriteFile(path, Schema(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(Schema()) {
		t.Errorf("%s is behind the settings; run go test ./internal/config -run TestSchemaFile -update", path)
	}
}

// The schema takes what Parse takes, and refuses the mistakes that it can know
// of.
func TestSchema(t *testing.T) {
	var schema map[string]any
	if err := json.Unmarshal(Schema(), &schema); err != nil {
		t.Fatal(err)
	}
	valid := func(src string) bool {
		doc, err := decode([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		return conforms(t, schema, doc)
	}
	good := []string{"", NewFile, defaults, Show(Default(), false), "keys.send = \"x\"", "keys.send = []", "[file_list]\nwidth = 16"}
	bad := []string{"[dif]", "diff = 1", "keys.diff = []", "[keys]\nsend = [\"\"]", "[keys]\nsend = [\"x\", \"x\"]", "[keys.diff]\nsend = [\"x\"]",
		"[file_list]\nwidth = 15", "[diff]\nscrolloff = -1", "[diff]\nscrolloff = 1.5"}
	for _, d := range All() {
		for _, v := range d.Values {
			good = append(good, d.Name+" = "+quoted(v))
		}
		wrong := `"no such value"`
		if d.Kind == Text {
			wrong = "1"
		}
		bad = append(bad, d.Name+" = "+wrong, d.Name+"x = true")
	}
	for _, d := range keymap.Defs() {
		bad = append(bad, d.Name()+" = 1")
	}
	for _, src := range good {
		if n := Parse([]byte(src)).Problems.Errors(); n > 0 || !valid(src) {
			t.Errorf("%d errors, valid is %v, for\n%s", n, valid(src), src)
		}
	}
	for _, src := range bad {
		if n := Parse([]byte(src)).Problems.Errors(); n == 0 || valid(src) {
			t.Errorf("%d errors, valid is %v, for\n%s", n, valid(src), src)
		}
	}
}

// conforms reports whether v is as the schema says. It knows only what Schema
// uses.
func conforms(t *testing.T, schema map[string]any, v any) bool {
	t.Helper()
	as := func(name string) map[string]any { m, _ := schema[name].(map[string]any); return m }
	kind := map[string]string{"string": "string", "int64": "integer", "float64": "number", "bool": "boolean", "[]interface {}": "array", "map[string]interface {}": "object"}[fmt.Sprintf("%T", v)]
	for word, want := range schema {
		ok := true
		switch word {
		case "$schema", "$id", "title", "description", "default":
		case "type":
			ok = want == kind
			if several, is := want.([]any); is {
				ok = slices.Contains(several, any(kind))
			}
		case "enum":
			list, _ := want.([]any)
			ok = slices.Contains(list, v)
		case "minimum":
			least, _ := want.(float64)
			n, is := v.(int64)
			ok = !is || float64(n) >= least
		case "minLength":
			least, _ := want.(float64)
			s, is := v.(string)
			ok = !is || float64(len(s)) >= least
		case "items":
			list, _ := v.([]any)
			for _, item := range list {
				ok = ok && conforms(t, as("items"), item)
			}
		case "uniqueItems":
			list, _ := v.([]any)
			for i, item := range list {
				ok = ok && !slices.Contains(list[:i], item)
			}
		case "properties", "additionalProperties":
			m, _ := v.(map[string]any)
			for name, inner := range m {
				p, there := as("properties")[name].(map[string]any)
				ok = ok && there && conforms(t, p, inner)
			}
		default:
			t.Errorf("the schema has %s, which is not checked here", word)
		}
		if !ok {
			return false
		}
	}
	return true
}

func TestGetAndSet(t *testing.T) {
	for name, v := range map[string]any{"diff.view": "split", "diff.wrap": false, "file_list.width": 16, "open.url": "firefox {url}"} {
		d, ok := Find(name)
		s := Default()
		if err := d.Set(&s, v); !ok || err != nil || d.Get(s) != v {
			t.Errorf("%s is %v after it was set to %v: %v", name, d.Get(s), v, err)
		}
	}
	for name, v := range map[string]any{"diff.view": "x", "diff.wrap": "true", "file_list.width": 0, "open.editor": "vi {x}", "agent.review_prefix": "\xff", "diff.scrolloff": math.Inf(1)} {
		d, _ := Find(name)
		s := Default()
		if err := d.Set(&s, v); err == nil || !strings.HasPrefix(err.Error(), name+": must ") && name != "open.editor" || !reflect.DeepEqual(s, Default()) {
			t.Errorf("%s is %v after it was set to %v: %v", name, d.Get(s), v, err)
		}
	}
	if _, ok := Find("keys.send"); ok {
		t.Error("the keys are not in the table")
	}
}
