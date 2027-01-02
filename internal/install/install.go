// Package install makes rexiew a part of Rex: it writes the Lua module that
// Rex loads, and the line of Rex's settings that loads it, and takes both out
// again.
//
// Rex's settings are the user's file, and a mistake in it takes all their
// keys. So nothing in it is changed that is not understood, the line is not
// added before the module is there, and the module is not removed before the
// line is.
package install

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/xdg"
)

// moduleText is the module, with a mark where the path of rexiew goes. A
// package manager can fill in the mark by itself.
//
//go:embed rexiew.lua
var moduleText string

// nixStore is the store of every Nix.
const nixStore = "/nix/store/"

const (
	programMark = `"@rexiew@"`
	// moduleHead starts every module, so that another file of the same name
	// is not taken for one.
	moduleHead = "-- rexiew for Rex:"
)

// What is added to init.lua. The comment is found again by its start, so that
// the rest of it can change.
const (
	addedMark = `-- Added by "rexiew install".`
	loadLine  = `require("rexiew").setup{}`
	added     = addedMark + " The settings are at the top of rexiew.lua.\n" + loadLine + "\n"
)

// Paths are the files that Install writes.
type Paths struct {
	Init   string // Rex's settings, init.lua
	Module string // rexiew.lua beside it, where Rex looks for it
	Config string // rexiew's own config.toml
}

// RexPaths are Rex's settings and the module beside them, as Rex finds them:
// $REX_CONFIG, or rex/init.lua in the config directory, which is %AppData% on
// Windows. Config is left empty.
func RexPaths(env xdg.Env) (Paths, error) {
	init := env.Get("REX_CONFIG")
	switch {
	case init == "":
		dir, err := rexHome(env)
		if err != nil {
			return Paths{}, err
		}
		init = filepath.Join(dir, "rex", "init.lua")
	case !filepath.IsAbs(init):
		// Rex takes it from the directory its server was started in.
		return Paths{}, errors.New("$REX_CONFIG is not an absolute path, so which file Rex reads is not known")
	}
	return Paths{Init: init, Module: filepath.Join(filepath.Dir(init), "rexiew.lua")}, nil
}

// Step is one thing that was done, or was not. Its texts are fit to print.
type Step struct {
	Text string
	// Show are lines of a file that go with Text, to add by hand or that were
	// removed, or empty.
	Show string
	// Failed is set when the step leaves something for the user to do.
	Failed bool
}

// installer does the steps and notes each. store is where Nix keeps what it
// builds, all of it read only.
type installer struct {
	store string
	steps []Step
}

func (s *installer) done(format string, args ...any) {
	s.steps = append(s.steps, Step{Text: say(format, args)})
}

func (s *installer) fail(format string, args ...any) {
	s.steps = append(s.steps, Step{Text: say(format, args), Failed: true})
}

// show adds lines to the last step.
func (s *installer) show(lines string) {
	s.steps[len(s.steps)-1].Show = text.Clean(lines).String()
}

// managed reports whether f is made by Nix, so that changing it is for the
// user's Nix configuration.
func (s *installer) managed(f file) bool { return strings.HasPrefix(f.real, s.store) }

// say is a message about files, whose names are made fit to print.
func say(format string, args []any) string {
	for i, a := range args {
		switch a := a.(type) {
		case string:
			args[i] = text.Name(a)
		case error:
			args[i] = text.Clean(a.Error()).Line()
		}
	}
	return fmt.Sprintf(format, args...)
}

// Install writes the module, which starts program, has init.lua load it, and
// writes config as rexiew's config file when there is none. Running it again
// changes only what is out of date.
func Install(p Paths, program, config string) []Step {
	s := installer{store: nixStore}
	s.install(p, program, config)
	return s.steps
}

func (s *installer) install(p Paths, program, config string) {
	if s.writeModule(p.Module, program) {
		s.addLoad(p)
	} else {
		s.fail("%s is not changed: with no module to load, Rex would take none of its settings", p.Init)
	}
	s.writeConfig(p.Config, config)
}

// moduleFor is the module that starts program.
func moduleFor(program string) string {
	return strings.Replace(moduleText, programMark, quote(program), 1)
}

// writeModule writes the module that starts program, and reports whether there
// is a module to load afterwards.
func (s *installer) writeModule(path, program string) bool {
	want := moduleFor(program)
	f, err := open(path)
	switch {
	case err != nil:
		s.fail("%s is not written: %v", path, err)
		return false
	case f.text == want:
		s.done("%s is up to date, and starts %s", path, program)
		return true
	case f.exists && !strings.HasPrefix(f.text, moduleHead):
		s.fail("%s is not a file of rexiew, so it is not replaced; move it away and run this again", path)
		return false
	case f.exists && s.managed(f):
		// The package that made it wrote its own path of rexiew into it.
		s.done("%s is managed by Nix, so it stays as it is, and starts the rexiew that your Nix configuration put in it", path)
		return true
	}
	if err := f.write(want); err != nil {
		if s.managed(f) {
			s.fail("%s is managed by Nix, so it is not written; have your Nix configuration put rexiew.lua there", path)
		} else {
			s.fail("%s is not written: %v; make it writable and run this again", path, err)
		}
		return f.exists
	}
	s.done("wrote %s, which starts %s", path, program)
	return true
}

func (s *installer) addLoad(p Paths) {
	path := p.Init
	byHand := func(format string, args ...any) {
		s.fail(format, args...)
		s.show(added)
	}
	f, err := open(path)
	if err != nil {
		byHand("%s is not changed: %v. Once it can be, add:", path, err)
		return
	}
	src, err := readLua(f.text)
	if err != nil {
		byHand("%s is not changed: %v. Once that is right, add:", path, err)
		return
	}
	if len(src.loads) > 0 {
		s.done("%s loads rexiew already, on line %d, and is not changed", path, src.line(src.loads[0]))
		return
	}
	if len(src.names) > 0 {
		s.done("%s names rexiew on line %d, and is not changed. If that does not load it, add:", path, src.line(src.names[0]))
		s.show(added)
		return
	}
	if other, line, found := usedElsewhere(p); found {
		s.done("%s names rexiew on line %d, so %s is not changed. If that does not load it, add:", other, line, path)
		s.show(added)
		return
	}
	if src.returns {
		byHand("%s is not changed: it ends with a return, and nothing can come after that. Before it, add:", path)
		return
	}
	before := f.text
	if before != "" && !strings.HasSuffix(before, "\n") {
		before += "\n"
	}
	switch err := f.write(before + added); {
	case err != nil && s.managed(f):
		byHand("%s is managed by Nix, so it is not changed. To the file your Nix configuration makes it from, add:", path)
	case err != nil:
		byHand("%s is not changed: %v. Add this to it yourself:", path, err)
	case f.exists:
		s.done("added to %s:", path)
		s.show(added)
	default:
		s.done("wrote %s with:", path)
		s.show(added)
	}
}

func (s *installer) writeConfig(path, config string) {
	if _, err := os.Lstat(path); err == nil {
		s.done("%s is there already, and is not changed", path)
		return
	}
	f, err := open(path)
	if err == nil {
		err = f.write(config)
	}
	if err != nil {
		s.fail("%s is not written: %v; rexiew runs without it, with the defaults", path, err)
		return
	}
	s.done("wrote %s, with no settings in it yet", path)
}

// Uninstall takes out what Install added: the line of init.lua, then the
// module, and the config file while it is still one of configs, as Install wrote
// it, now or in an earlier version.
func Uninstall(p Paths, configs ...string) []Step {
	s := installer{store: nixStore}
	s.uninstall(p, configs)
	return s.steps
}

func (s *installer) uninstall(p Paths, configs []string) {
	if s.removeLoad(p.Init) {
		if other, line, found := usedElsewhere(p); found {
			s.fail("%s stays: %s names rexiew on line %d, and if it loads it, Rex would stop there without it. Take that out, and run this again", p.Module, other, line)
		} else {
			s.removeModule(p.Module)
		}
	} else {
		s.fail("%s stays: init.lua may load it, and without it Rex would then take none of its settings", p.Module)
	}
	s.removeConfig(p.Config, configs)
}

// removeLoad reports whether init.lua no longer needs the module.
func (s *installer) removeLoad(path string) bool {
	f, err := open(path)
	if err != nil {
		s.fail("%s is not changed: %v", path, err)
		return false
	}
	if !f.exists {
		s.done("%s is not there", path)
		return true
	}
	src, err := readLua(f.text)
	if err != nil {
		s.fail("%s is not changed: %v", path, err)
		return false
	}
	if len(src.loads)+len(src.names) == 0 {
		s.done("%s does not load rexiew", path)
		return true
	}
	// What the user wrote around it, such as a variable that holds the
	// module, cannot be taken out without knowing what else uses it.
	var lines []string
	var cuts []span
	for _, i := range slices.Concat(src.loads, src.names) {
		if c, ok := src.setupStatement(i); ok {
			cuts = append(cuts, c)
		} else {
			lines = append(lines, fmt.Sprint(src.line(i)))
		}
	}
	if len(lines) > 0 {
		s.fail("%s is not changed: it uses rexiew on line "+strings.Join(lines, ", ")+" in a way that rexiew install did not write. Take that out, and run this again", path)
		return false
	}
	after, removed := f.text, ""
	for _, c := range slices.Backward(cuts) {
		removed = after[c.start:c.end] + removed
		after = after[:c.start] + after[c.end:]
	}
	if after == "" && !f.linked {
		err = f.remove()
	} else {
		err = f.write(after)
	}
	switch {
	case err != nil && s.managed(f):
		s.fail("%s is managed by Nix, so it is not changed. From the file your Nix configuration makes it from, take out:", path)
	case err != nil:
		s.fail("%s is not changed: %v. Take this out of it yourself:", path, err)
	case after == "" && !f.linked:
		s.done("removed %s, which had only:", path)
	default:
		s.done("removed from %s:", path)
	}
	s.show(removed)
	return err == nil
}

func (s *installer) removeModule(path string) {
	f, err := open(path)
	switch {
	case err != nil:
		s.fail("%s is not removed: %v", path, err)
	case !f.exists:
		s.done("%s is not there", path)
	case !strings.HasPrefix(f.text, moduleHead):
		s.done("%s is not a file of rexiew, and stays", path)
	case s.managed(f):
		s.done("%s is managed by Nix, and stays until your Nix configuration leaves it out", path)
	case f.linked:
		// The link is the user's own, and so is the place it leads to.
		s.done("%s is a link to %s, and both stay; Rex no longer loads them", path, f.real)
	default:
		if err := f.remove(); err != nil {
			s.fail("%s is not removed: %v; Rex no longer loads it", path, err)
			return
		}
		s.done("removed %s", path)
	}
}

func (s *installer) removeConfig(path string, configs []string) {
	f, err := open(path)
	switch {
	case err != nil:
		s.done("%s stays: %v", path, err)
	case !f.exists:
		// Nothing to say: it was not needed.
	case !slices.Contains(configs, f.text) || f.linked:
		s.done("%s has your settings, and stays", path)
	default:
		if err := f.remove(); err != nil {
			s.fail("%s is not removed: %v", path, err)
			return
		}
		s.done("removed %s, which had no settings in it", path)
	}
}
