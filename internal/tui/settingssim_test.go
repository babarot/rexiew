package tui

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// simKeyChanges are keys that the config file gives the actions. The keys that
// the steps go by, as esc, c and the numbers, stay as they are.
var simKeyChanges = []string{
	"", "",
	"[keys]\nwrap = [\"p\"]\nlist-position = [\"w\"]\n",
	"[keys]\nsettings = [\"w\"]\nwrap = [\",\"]\n",
	"[keys]\ncopy = [\"S\"]\nsend-to = [\"s\"]\nsend = [\"y\"]\n",
	"[keys.diff]\ndelete = [\"v\"]\nselect = [\"d\"]\n",
	"[keys]\nrendered = [\"m\", \"x\"]\nwrap = \"p\"\n",
}

// simConfig is a config file with some settings, or with mistakes.
func (s *simulation) simConfig() string {
	var changes []config.Change
	for _, d := range offered() {
		if s.rnd.IntN(4) == 0 {
			v := any(s.rnd.IntN(2) == 0)
			if d.Kind == config.Choice {
				v = d.Values[s.rnd.IntN(len(d.Values))]
			}
			changes = append(changes, config.Change{Name: d.Name, Value: v})
		}
	}
	out := "# mine\n" + config.Fragment(changes)
	switch s.rnd.IntN(8) {
	case 0:
		out += "[open]\nurl = 1\n"
	case 1:
		out += "[open\n"
	case 2:
		out += "[forge]\ngithub = \"ghe.example.com\"\n"
	}
	return out + simKeyChanges[s.rnd.IntN(len(simKeyChanges))]
}

func (s *simulation) writeConfig(src string) {
	s.t.Helper()
	if err := os.WriteFile(s.conf.path, []byte(src), 0o644); err != nil {
		s.t.Fatal(err)
	}
}

// setting has the config file change, or saves to it fail, or tries settings in
// the popup and maybe saves them.
func (s *simulation) setting() string {
	s.t.Helper()
	switch s.rnd.IntN(8) {
	case 0, 1:
		src := s.simConfig()
		s.writeConfig(src)
		return fmt.Sprintf("the config file is %q", src)
	case 2:
		err := []error{nil, nil, errors.New("no luck"), &config.Unwritable{Path: "/nix/store/x", Err: config.ErrNix}}[s.rnd.IntN(4)]
		s.conf.fail(err)
		return fmt.Sprintf("saves of the settings give %v", err)
	case 3: // as the file can have it, also while something is written
		on := s.m.settings.Diff.Files != config.FilesAll
		s.run(s.m.try(filesSetting(), filesOf(on)))
		s.take(nil)
		return fmt.Sprint("all files: ", on)
	}
	m := s.m
	bound := m.settings.Keys.Bound(keymap.Settings)
	if m.writing() || m.typesInto() != nil || m.trip.typed || len(m.held) > 0 {
		return "no settings"
	}
	if _, ok := m.over.(*settingsPopup); !ok {
		s.take(keyPress(bound[0]))
	}
	what := "settings"
	for range s.rnd.IntN(12) {
		if _, ok := m.over.(*settingsPopup); !ok {
			break
		}
		k := []string{"j", "j", "j", "k", "l", "enter", "left", "right", "pgdown", "s", "r", "y", "e", "esc"}[s.rnd.IntN(14)]
		what += " " + k
		s.take(keyPress(k))
		if s.rnd.IntN(4) == 0 {
			d := time.Duration(s.rnd.IntN(400)) * time.Millisecond
			what += " " + d.String()
			s.pass(d)
		}
	}
	return what
}

// keysHeld checks, after what it gives is called, that no wait for a second press
// goes on with other keys than it began with.
func (s *simulation) keysHeld() func() {
	m := s.m
	keys := m.settings.Keys
	return func() {
		s.t.Helper()
		if m.settings.Keys.Equal(keys) {
			return
		}
		s.rebound++
		if len(m.held) > 0 || m.asking != (question{}) || m.diff.AsksDelete() {
			s.t.Fatalf("the keys changed while %v are held and %+v is asked", m.held, m.asking)
		}
	}
}

// quietSettings checks the settings once nothing more comes, saves what was
// tried, and leaves the keys as they are at first.
func (s *simulation) quietSettings() {
	s.t.Helper()
	m := s.m
	s.conf.fail(nil)
	if m.settings.saving != nil {
		s.t.Error("a save of the settings never ended")
	}
	tried := m.settings.unsaved()
	other := "# other\n[diff]\nfiles = " + strconv.Quote(filesOf(s.rnd.IntN(2) == 0)) + "\n"
	s.writeConfig(other)
	was := m.settings.file
	s.pass(5 * time.Second)
	for _, d := range offered() {
		// What changed in the file is that of the file, and the rest stays.
		want := d.Get(config.Parse([]byte(other)).Settings)
		i := slices.IndexFunc(tried, func(c config.Change) bool { return c.Name == d.Name })
		if i >= 0 && d.Get(was) == want {
			want = tried[i].Value
		}
		if got := d.Get(m.settings.Settings); got != want {
			s.t.Errorf("%s is %v, and is to be %v", d.Name, got, want)
		}
	}
	if !m.settings.Keys.Equal(keymap.Default()) || len(m.settings.problems) > 0 {
		s.t.Errorf("the file is not in use: %v", m.settings.problems)
	}
	tried = m.settings.unsaved()
	s.pass(5 * time.Second) // for what the file had read again, as keys wait for that
	s.keys("esc", "esc", "esc", "esc", ",", "s")
	s.pass(5 * time.Second)
	if len(m.settings.unsaved()) > 0 {
		s.t.Errorf("not saved: %v, with the popup %T", m.settings.unsaved(), m.over)
	}
	f := config.Load(s.conf.path)
	for _, c := range tried {
		if d, _ := config.Find(c.Name); d.Get(f.Settings) != c.Value {
			s.t.Errorf("%s was saved as %v, and is %v", c.Name, c.Value, d.Get(f.Settings))
		}
	}
	s.keys("esc", "esc")
	s.pass(messageTime)
}
