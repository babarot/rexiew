package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// guides are the documents for the user.
var guides = []string{"README.md", "docs/install.md", "docs/settings.md", "docs/usage.md"}

var (
	inCode    = regexp.MustCompile("`([^`\n]+)`")
	tomlBlock = regexp.MustCompile("(?s)```toml\n(.*?)```")
	link      = regexp.MustCompile(`\]\(([^)\s]+)\)`)
	heading   = regexp.MustCompile(`(?m)^#+ (.+)$`)
	noAnchor  = regexp.MustCompile(`[^\p{L}\p{N} _-]`)
	// dotted is what looks like the name of a setting: a table of the config
	// file, and something in it.
	dotted = regexp.MustCompile(`^([a-z_]+)\.([a-z_.-]+)$`)
)

func document(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestDocumentedSettings checks that every setting the documents name is one,
// and that the config files in them have no mistakes.
func TestDocumentedSettings(t *testing.T) {
	var tables, names []string
	for _, s := range config.All() {
		table, _, _ := strings.Cut(s.Name, ".")
		tables, names = append(tables, table), append(names, s.Name)
	}
	for _, d := range keymap.Defs() {
		tables, names = append(tables, "keys"), append(names, d.Name(), string(d.Table))
	}
	for _, path := range guides {
		src := document(t, path)
		for _, m := range inCode.FindAllStringSubmatch(src, -1) {
			name, _, _ := strings.Cut(m[1], " = ")
			if d := dotted.FindStringSubmatch(name); d != nil && slices.Contains(tables, d[1]) && !slices.Contains(names, name) {
				t.Errorf("%s names %s, which is no setting", path, name)
			}
		}
		for _, m := range tomlBlock.FindAllStringSubmatch(src, -1) {
			for _, p := range config.Parse([]byte(m[1])).Problems {
				t.Errorf("%s has a config file with a mistake: %s", path, p.Message())
			}
		}
	}
}

// TestSettingsTable checks that docs/settings.md has every setting, with its
// default and with the values to choose from.
func TestSettingsTable(t *testing.T) {
	const path = "docs/settings.md"
	_, rest, _ := strings.Cut(document(t, path), "<!-- settings:start -->\n")
	table, _, ok := strings.Cut(rest, "<!-- settings:end -->")
	if !ok {
		t.Fatalf("%s has no table of the settings", path)
	}
	var want, got []string
	rows := map[string][]string{}
	for l := range strings.Lines(table) {
		cells := strings.Split(strings.Trim(strings.TrimSpace(l), "|"), "|")
		if name := strings.Trim(cells[0], " `"); strings.Contains(name, ".") {
			got, rows[name] = append(got, name), cells
		}
	}
	for _, s := range config.All() {
		want = append(want, s.Name)
		cells := rows[s.Name]
		if len(cells) != 4 {
			t.Errorf("%s has no row of four cells for %s", path, s.Name)
			continue
		}
		def := fmt.Sprintf("`%v`", s.Get(config.Default()))
		switch v := s.Get(config.Default()).(type) {
		case string:
			def = fmt.Sprintf("`%q`", v)
		case int:
			if s.Optional {
				def = ""
			}
		}
		if has := strings.TrimSpace(cells[1]); has != def {
			t.Errorf("%s: the default of %s is %s, not %s", path, s.Name, def, has)
		}
		for _, v := range s.Values {
			if !strings.Contains(cells[1]+cells[3], v) {
				t.Errorf("%s: %s can be %s as well", path, s.Name, v)
			}
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s has the settings\n%q\nand they are\n%q", path, got, want)
	}
}

// TestDocumentedKeys checks that each key in a table of keys does something, by
// default. What it does is for the reader to compare with the list of ?.
func TestDocumentedKeys(t *testing.T) {
	known := map[string]bool{}
	for _, d := range keymap.Defs() {
		for _, k := range d.Keys {
			known[k] = true
		}
	}
	for _, f := range keymap.Fixed() {
		known[f.Key] = true
	}
	n := 0
	for _, path := range guides {
		keys := false // in such a table
		for l := range strings.Lines(document(t, path)) {
			if !strings.HasPrefix(l, "|") {
				keys = false
				continue
			}
			// A | is written \| in a table.
			first, _, _ := strings.Cut(strings.ReplaceAll(l[1:], `\|`, "\x00"), "|")
			if strings.TrimSpace(first) == "Key" {
				keys = true
			}
			if !keys {
				continue
			}
			for _, m := range inCode.FindAllStringSubmatch(first, -1) {
				n++
				if k := strings.ReplaceAll(m[1], "\x00", "|"); !known[k] {
					t.Errorf("%s has the key %s, which does nothing", path, k)
				}
			}
		}
	}
	if n == 0 {
		t.Error("no table of keys was found")
	}
}

// TestDocumentLinks checks that the links between the documents lead somewhere.
func TestDocumentLinks(t *testing.T) {
	for _, path := range guides {
		for _, m := range link.FindAllStringSubmatch(document(t, path), -1) {
			if strings.Contains(m[1], "://") {
				continue
			}
			file, anchor, _ := strings.Cut(m[1], "#")
			to := path
			if file != "" {
				to = filepath.Join(filepath.Dir(path), file)
			}
			if _, err := os.Stat(to); err != nil {
				t.Errorf("%s links to %s: %v", path, m[1], err)
				continue
			}
			if anchor == "" {
				continue
			}
			var anchors []string
			for _, h := range heading.FindAllStringSubmatch(document(t, to), -1) {
				a := noAnchor.ReplaceAllString(strings.ToLower(h[1]), "")
				anchors = append(anchors, strings.ReplaceAll(a, " ", "-"))
			}
			if !slices.Contains(anchors, anchor) {
				t.Errorf("%s links to %s, and there is no such heading", path, m[1])
			}
		}
	}
}
