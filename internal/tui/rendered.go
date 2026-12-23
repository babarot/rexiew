package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// rendering is how Markdown files are shown.
type rendering struct {
	// rendered tells that they are to be shown rendered. The pane can be behind
	// it: a file is split into blocks beside the screen, which shows the source
	// until then, and nothing changes under a comment that is being written.
	rendered bool
	// md is the file shown as Markdown, or why it cannot be, and nil while it
	// is shown as its source for another reason.
	md *changes.Markdown
	// splitting tells that the file shown is being split, and came is what
	// that gave.
	splitting  bool
	came       markdownMsg
	dropRender context.CancelFunc // ends what is asked for
	// toldSource is the file that the user was told of why it is not rendered.
	toldSource string
}

type (
	markdownMsg struct {
		file changes.File
		md   *changes.Markdown
	}
	codeMsg struct {
		md   *changes.Markdown
		code *changes.Code
	}
)

// prepared is a file ready to be shown: its lines, and its blocks when it is to
// be rendered.
type prepared struct {
	text *changes.Text
	md   *changes.Markdown
}

// renders reports whether a file is to be shown rendered.
func (m *model) renders(f changes.File) bool {
	return m.rendered && changes.IsMarkdown(f.Path) && why(f) == hasLines
}

// enough reports whether p is all there is to show of f. A rendered file is not
// shown as its source for a moment when it was written to.
func (m *model) enough(f changes.File, p prepared) bool {
	return p.text != nil && (p.md != nil || !m.renders(f))
}

// readyOf is what of f is ready.
func (m *model) readyOf(f changes.File) (prepared, *changes.Colors) {
	var p prepared
	t, c := m.files.Ready(f)
	p.text = t
	if m.renders(f) {
		p.md = m.files.ReadyMarkdown(f)
	}
	return p, c
}

// prepare makes f ready, beside the screen. The error is the cause of ctx.
func (m *model) prepare(f changes.File) func(ctx context.Context) (prepared, error) {
	renders := m.renders(f)
	return func(ctx context.Context) (p prepared, err error) {
		if p.text, err = m.files.Text(ctx, f); err == nil && renders {
			p.md, err = m.files.Markdown(ctx, f, p.text)
		}
		return p, err
	}
}

// render brings the pane to what is asked for. Update calls it after every
// message.
func (m *model) render() tea.Cmd {
	f := m.shown
	switch wanted := m.renders(f); {
	case m.lines == nil || m.writing():
		return nil
	case wanted == (m.md != nil):
		if !wanted && m.splitting {
			m.endRender()
		}
		return nil
	case !wanted:
		m.unrender()
		m.diff.SetAsSource(text.Line{})
		m.diff.SetRendered(nil)
		return nil
	}
	md := m.files.ReadyMarkdown(f)
	if md == nil && m.came.file == f {
		md = m.came.md
	}
	if md != nil {
		m.came = markdownMsg{}
		r, cmd := m.blocks(md)
		m.diff.SetAsSource(m.asSource())
		m.diff.SetRendered(r)
		return tea.Batch(cmd, m.tellSource(f, true))
	}
	if m.splitting {
		return nil
	}
	ctx, t := m.beginRender(), m.lines
	m.splitting = true
	return m.jobs.run(func() tea.Msg {
		md, err := m.files.Markdown(ctx, f, t)
		if err != nil { // it is not wanted any more
			return nil
		}
		return markdownMsg{f, md}
	})
}

func (m *model) onMarkdown(msg markdownMsg) {
	if msg.file == m.shown {
		m.splitting, m.came = false, msg
	}
}

func (m *model) beginRender() context.Context {
	m.endRender()
	ctx, stop := context.WithCancel(m.jobs.ctx)
	m.dropRender = stop
	return ctx
}

func (m *model) endRender() {
	if m.dropRender != nil {
		m.dropRender()
	}
	m.dropRender, m.splitting, m.came = nil, false, markdownMsg{}
}

// unrender forgets the file shown as Markdown.
func (m *model) unrender() {
	m.endRender()
	m.md = nil
}

// blocks takes md as that of the file shown. It gives what the pane is to have
// of it, nil when that is the source, and asks for the colors of its code.
func (m *model) blocks(md *changes.Markdown) (*diffpane.Rendered, tea.Cmd) {
	m.md = md
	if md == nil || md.Why != nil {
		return nil, nil
	}
	code, all := m.files.ReadyCode(md)
	r := &diffpane.Rendered{Doc: md.Doc, Items: md.Items, Code: code.Lines,
		Source: text.Clean(m.settings.Keys.Hint(keymap.Rendered, keymap.InDiff)).Line()}
	if all {
		return r, nil
	}
	ctx := m.beginRender()
	return r, m.jobs.run(func() tea.Msg {
		c, err := m.files.Code(ctx, md)
		if err != nil {
			return nil
		}
		return codeMsg{md, c}
	})
}

func (m *model) onCode(msg codeMsg) {
	if msg.md == m.md {
		m.diff.SetCode(msg.code.Lines)
	}
}

// asSource is why the file shown is not rendered though it is to be.
func (m *model) asSource() text.Line {
	if m.md == nil || m.md.Why == nil {
		return text.Line{}
	}
	return text.Clean(m.md.Why.Error()).Line()
}

// tellSource says that. The frame of the pane tells it too, so what was not
// asked for just now is said only where there is no frame, and once.
func (m *model) tellSource(f changes.File, asked bool) tea.Cmd {
	why := m.asSource()
	if why.String() == "" || !asked && (m.toldSource == f.Path || !m.narrow()) {
		return nil
	}
	m.toldSource = f.Path
	return m.say(why)
}

// toggleRendered changes how Markdown files are shown, this one and the others.
func (m *model) toggleRendered() tea.Cmd {
	switch {
	case !changes.IsMarkdown(m.shown.Path):
		return m.say(text.Const("not a Markdown file"))
	case m.lines != nil && why(m.shown) != hasLines: // and else it is still being read
		return m.say(text.Const("this file has no lines to render"))
	case m.asSource().String() != "":
		return m.say(m.asSource())
	}
	m.rendered = !m.rendered
	return m.render()
}

// renderHint is the way to the other view of a Markdown file, and empty where
// there is none.
func (m *model) renderHint(in keymap.Place) hint {
	switch {
	case m.lines == nil || !changes.IsMarkdown(m.shown.Path) || why(m.shown) != hasLines || m.asSource().String() != "":
		return hint{}
	case m.diff.Rendered():
		return m.hint(keymap.Rendered, in, text.Const("source"))
	}
	return m.hint(keymap.Rendered, in, text.Const("rendered"))
}

// inSource says that what was changed is not seen in the rendered view.
func (m *model) inSource() tea.Cmd {
	if !m.diff.Rendered() {
		return nil
	}
	k := text.Clean(m.settings.Keys.Hint(keymap.Rendered, keymap.InDiff)).Line()
	if k.String() == "" {
		return m.say(text.Const("this is for the source"))
	}
	return m.say(text.Concat(text.Const("this is for the source · "), k, text.Const(" to see")))
}
