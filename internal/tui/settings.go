package tui

import (
	"context"
	"errors"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

const (
	// saveLimit is how long a save of the settings can take. It is not stopped
	// when the program ends, which waits for it.
	saveLimit = 10 * time.Second
	// keysPause is how long no key was pressed before the keys become others: a
	// key that is held down, or the second of two, is not to do another thing
	// than the first. A key held down begins to repeat after less.
	keysPause = 2 * time.Second
)

// settings are the settings in use, and those of the config file. What the user
// tried and did not save is where the two differ, so it is kept nowhere else.
//
// How the screen is now is not here: the keys of the screen change that, and
// the settings are only what it began with.
type settings struct {
	config.Settings // in use
	file            config.Settings
	problems        config.Problems
	reading         int // of the last config.File taken in
	// saving is what is being written to the file, or nil.
	saving []config.Change
}

// offered are the settings that can be tried on the screen: those that are a
// choice of a few, in the order they are listed.
func offered() []config.Setting {
	all := config.All()
	var out []config.Setting
	for _, name := range []string{
		"theme.mode", "theme.dark", "theme.light", "diff.view", "diff.files", "diff.wrap", "diff.signs", "diff.sent_comments", "panes.frame",
		"file_list.position", "pr_info.position", "start.scope", "start.markdown", "agent.focus_after_send", "agent.submit_after_send", "release.check",
	} {
		if i := slices.IndexFunc(all, func(d config.Setting) bool { return d.Name == name }); i >= 0 {
			out = append(out, all[i])
		}
	}
	return out
}

// unsaved are the settings that were tried and are not those of the file.
func (s *settings) unsaved() []config.Change {
	var out []config.Change
	for _, d := range offered() {
		if v := d.Get(s.Settings); v != d.Get(s.file) {
			out = append(out, config.Change{Name: d.Name, Value: v})
		}
	}
	return out
}

// revert has the settings of the file in use again.
func (s *settings) revert() {
	for _, d := range offered() {
		_ = d.Set(&s.Settings, d.Get(s.file)) // it is one that the file had
	}
}

// take takes in the file as it is now. A setting that changed in it is in use
// from now on, tried or not, and what was tried of the others stays. What this
// rexiew is saving is no news: something else can have been tried since.
//
// The keys are left for takeKeys.
func (s *settings) take(f config.File) {
	if f.Reading < s.reading { // a later one was faster
		return
	}
	for _, d := range config.All() {
		v := d.Get(f.Settings)
		if v != d.Get(s.file) && !slices.Contains(s.saving, config.Change{Name: d.Name, Value: v}) {
			_ = d.Set(&s.Settings, v)
		}
	}
	s.file, s.problems, s.reading = f.Settings, f.Problems, f.Reading
}

// ConfigFile is the config file, which the user or another rexiew can write to at
// any time. Every method can block.
type ConfigFile interface {
	// Next waits for the file to change, and gives it.
	Next(ctx context.Context) (config.File, error)
	// Save makes the changes in the file, and gives it as it is then. An error is
	// a *config.Unwritable when the user has to do it.
	Save(ctx context.Context, changes []config.Change) (config.File, error)
	// Read gives the file as it is now, which Next does not tell of again.
	Read() config.File
}

type (
	configMsg struct{ file config.File }
	// readConfigMsg has the file as its editor left it.
	readConfigMsg  struct{ file config.File }
	savedConfigMsg struct {
		p       *settingsPopup
		changes []config.Change
		file    config.File
		err     error
	}
)

// nextConfig waits for the config file to change.
func (m *model) nextConfig() tea.Cmd {
	return m.call(func(ctx context.Context) tea.Msg {
		f, err := m.config.Next(ctx)
		if err != nil { // the program has ended
			return nil
		}
		return configMsg{f}
	})
}

func (m *model) onConfig(msg configMsg) tea.Cmd {
	return tea.Batch(m.takeConfig(msg.file), m.nextConfig())
}

func (m *model) takeConfig(f config.File) tea.Cmd {
	was := m.settings.Settings
	m.settings.take(f)
	if p, ok := m.over.(*keysPopup); ok { // it tells of the mistakes
		p.help.SetKeys(p.told())
	}
	return m.settle(was, false)
}

// try has a setting be v until it is saved, reverted or the program ends.
func (m *model) try(d config.Setting, v any) tea.Cmd {
	was := m.settings.Settings
	_ = d.Set(&m.settings.Settings, v) // it is one of its values
	return m.settle(was, true)
}

func (m *model) revertSettings() tea.Cmd {
	was := m.settings.Settings
	m.settings.revert()
	return m.settle(was, true)
}

// settle has the screen go by the settings that are not as they were. It is the
// one place that tells when a setting takes effect:
//
//   - theme, diff, panes, file_list and pr_info do now. Only what changed does:
//     what the user turned with a key since, and the size the list was given,
//     stay.
//   - start is what rexiew opens with. It does now only where it was changed on
//     the screen, for one to see it. In the others the user is looking at
//     something else.
//   - keys do in takeKeys, once no key is on its way.
//   - agent does for the next send: one that was asked for goes by what it was
//     then. A press that waits for the one that sends has to be made again when
//     the enter after a send changes, as the screen told of another send.
//   - release does now: rexiew looks for a newer one when it is turned on, and
//     tells of none any more when it is turned off.
//   - open and forge are read from the file, by those who open and read. The
//     pull request is looked for once more.
func (m *model) settle(was config.Settings, here bool) tea.Cmd {
	now := m.settings.Settings
	var cmds []tea.Cmd
	if now.Theme != was.Theme {
		cmds = append(cmds, m.retheme())
	}
	if now.Diff != was.Diff || now.Panes != was.Panes || now.FileList != was.FileList || now.PRInfo != was.PRInfo {
		cmds = append(cmds, m.onRelease()) // where the mouse was pressed is elsewhere now
	}
	d := m.diff.Settings()
	bring(&d.View, was.Diff.View, now.Diff.View)
	bring(&d.Wrap, was.Diff.Wrap, now.Diff.Wrap)
	bring(&d.Signs, was.Diff.Signs, now.Diff.Signs)
	bring(&d.ScrollOff, was.Diff.ScrollOff, now.Diff.ScrollOff)
	bring(&d.SentComments, was.Diff.SentComments, now.Diff.SentComments)
	m.setDiff(d)
	if now.Diff.Files != was.Diff.Files {
		m.onChanges(func() { cmds = append(cmds, m.restack(now.Diff.Files == config.FilesAll)) })
		m.showComments()
	}
	if now.Diff.SentComments != was.Diff.SentComments {
		m.showComments()
	}
	if p, ok := m.over.(*searchPopup); ok {
		p.preview.pane.SetSettings(m.previewed())
	}
	if bring(&m.listSide, was.FileList.Position, now.FileList.Position) {
		m.hidden = false
	}
	if bring(&m.infoSide, was.PRInfo.Position, now.PRInfo.Position) {
		m.hidden = false
	}
	if here {
		rendered := m.rendered
		if bring(&rendered, was.Start.Markdown == config.MarkdownRendered, now.Start.Markdown == config.MarkdownRendered) {
			m.rendered = rendered // render does the rest
		}
		if now.Start.Scope != was.Start.Scope {
			cmds = append(cmds, m.toScope(startScope(now.Start)))
		}
	}
	if now.Agent.SubmitAfterSend != was.Agent.SubmitAfterSend && m.asking.what == askSend {
		m.unask()
	}
	if now.Release != was.Release && m.news.started { // else it goes by it then
		cmds = append(cmds, m.checkReleases())
	}
	if now.Forge != was.Forge { // the repository can be on one of them
		cmds = append(cmds, m.follows(m.pr.next.Refs()))
	}
	return tea.Batch(cmds...)
}

// bring has shown be what a setting is now when it is not what it was, and
// reports that.
func bring[T comparable](shown *T, was, now T) bool {
	if now == was {
		return false
	}
	*shown = now
	return true
}

// startScope is the scope that rexiew opens with.
func startScope(s config.Start) comment.Scope {
	switch s.Scope {
	case config.ScopeBranch:
		return comment.Branch
	case config.ScopeLastTurn:
		return comment.LastTurn
	}
	return comment.Uncommitted
}

// takeKeys has the keys of the config file in use, once no key press is on its
// way: one that is held, or was just pressed, was meant as the keys were. What
// waits for a second press has to be asked again. Update calls it after every
// message.
func (m *model) takeKeys() tea.Cmd {
	keys := m.settings.file.Keys
	if m.settings.Keys.Equal(keys) || len(m.held) > 0 {
		return nil
	}
	if rest := keysPause - time.Since(m.keyed); rest > 0 {
		if m.keysOn.runs {
			return nil
		}
		return m.keysOn.after(rest, func() tea.Cmd { return nil })
	}
	m.settings.Keys = keys
	m.unask()
	for _, s := range m.sheets() {
		s.diff.SetSourceKey(m.sourceKey())
	}
	if p, ok := m.over.(*keysPopup); ok {
		p.help.SetKeys(p.told())
	}
	return nil
}

// sourceKey is the key that shows a rendered file as its source.
func (m *model) sourceKey() text.Line {
	return text.Clean(m.settings.Keys.Hint(keymap.Rendered, keymap.InDiff)).Line()
}

// save writes what was tried to the config file.
func (p *settingsPopup) save() tea.Cmd {
	m := p.m
	changes := m.settings.unsaved()
	switch {
	case m.settings.saving != nil:
		return nil
	case len(changes) == 0:
		return m.say(text.Const("nothing to save"))
	}
	m.settings.saving = changes
	return m.jobs.run(func() tea.Msg {
		ctx, done := context.WithTimeout(context.WithoutCancel(m.jobs.ctx), saveLimit)
		defer done()
		f, err := m.config.Save(ctx, changes)
		return savedConfigMsg{p, changes, f, err}
	})
}

// onSavedConfig keeps what was tried when it could not be saved.
func (m *model) onSavedConfig(msg savedConfigMsg) tea.Cmd {
	defer func() { m.settings.saving = nil }()
	open := m.over == popup(msg.p)
	if msg.err != nil {
		m.log.Warn("cannot save the settings", logging.KeyError, msg.err)
		u, byHand := errors.AsType[*config.Unwritable](msg.err)
		if byHand && open {
			msg.p.refuse(u, false)
			return nil
		}
		return m.say(text.Concat(text.Const("not saved: config.toml: "), text.Clean(msg.err.Error()).Line()))
	}
	cmd := m.takeConfig(msg.file)
	if open && len(m.settings.unsaved()) == 0 {
		m.closePopup()
	}
	return tea.Batch(cmd, m.say(text.Concat(text.Const("saved "), settingsOf(len(msg.changes)), text.Const(" to "), m.configPath)))
}

func settingsOf(n int) text.Line {
	return plural(n, text.Const(" setting"), text.Const(" settings"))
}
