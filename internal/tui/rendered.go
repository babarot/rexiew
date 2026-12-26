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
}

type (
	markdownMsg struct {
		sheet *sheet
		file  changes.File
		md    *changes.Markdown
	}
	codeMsg struct {
		sheet *sheet
		md    *changes.Markdown
		code  *changes.Code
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

func (m *model) renderAll() tea.Cmd {
	var cmds []tea.Cmd
	for _, s := range m.desk.sheets() {
		cmds = append(cmds, m.render(s))
	}
	return tea.Batch(cmds...)
}

// render brings the pane of a sheet to what is asked for. Update calls it after
// every message.
func (m *model) render(s *sheet) tea.Cmd {
	f := s.shown
	switch wanted := m.renders(f); {
	case s.lines == nil || m.writing():
		return nil
	case wanted == (s.md != nil):
		if !wanted && s.splitting {
			s.endRender()
		}
		return nil
	case !wanted:
		s.unrender()
		s.diff.SetAsSource(text.Line{})
		s.diff.SetRendered(nil)
		return nil
	}
	md := m.files.ReadyMarkdown(f)
	if md == nil && s.came.file == f {
		md = s.came.md
	}
	if md != nil {
		s.came = markdownMsg{}
		r, cmd := m.blocks(s, md)
		s.diff.SetAsSource(s.asSource())
		s.diff.SetRendered(r)
		return tea.Batch(cmd, m.tellSource(s, f, true))
	}
	if s.splitting {
		return nil
	}
	s.endRender()
	ctx, _ := s.splits.begin(m.jobs.ctx)
	t := s.lines
	s.splitting = true
	return m.jobs.run(func() tea.Msg {
		md, err := m.files.Markdown(ctx, f, t)
		if err != nil { // it is not wanted any more
			return nil
		}
		return markdownMsg{s, f, md}
	})
}

func (m *model) onMarkdown(msg markdownMsg) {
	if s := msg.sheet; msg.file == s.shown {
		s.splitting, s.came = false, msg
	}
}

// blocks takes md as that of the file a sheet shows. It gives what the pane is to
// have of it, nil when that is the source, and asks for the colors of its code.
func (m *model) blocks(s *sheet, md *changes.Markdown) (*diffpane.Rendered, tea.Cmd) {
	s.md = md
	if md == nil || md.Why != nil {
		return nil, nil
	}
	code, all := m.files.ReadyCode(md)
	r := &diffpane.Rendered{Doc: md.Doc, Items: md.Items, Code: code.Lines,
		Source: m.sourceKey()}
	if all {
		return r, nil
	}
	s.endRender()
	ctx, _ := s.splits.begin(m.jobs.ctx)
	return r, m.jobs.run(func() tea.Msg {
		c, err := m.files.Code(ctx, md)
		if err != nil {
			return nil
		}
		return codeMsg{s, md, c}
	})
}

func (m *model) onCode(msg codeMsg) {
	if s := msg.sheet; msg.md == s.md {
		s.diff.SetCode(msg.code.Lines)
	}
}

// tellSource says why the file of a sheet is not rendered though it is to be. The
// frame of the pane tells it too, so what was not asked for just now is said only
// where there is no frame, and once.
func (m *model) tellSource(s *sheet, f changes.File, asked bool) tea.Cmd {
	why := s.asSource()
	if s != m.sheet || why.String() == "" || !asked && (s.toldSource == f.Path || !m.narrow()) {
		return nil
	}
	s.toldSource = f.Path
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
	return m.renderAll()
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
	k := m.sourceKey()
	if k.String() == "" {
		return m.say(text.Const("this is for the source"))
	}
	return m.say(text.Concat(text.Const("this is for the source · "), k, text.Const(" to see")))
}
