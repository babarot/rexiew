package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
)

// preview shows a file as it is now, at a line, below what a search found.
type preview struct {
	m    *model
	pane *diffpane.Pane
	// want is the place that is chosen and has the words, and has what the pane
	// shows. They differ while the file is being read.
	want, has view
	loading   bool
	reads     latest // the file, and then its colors
}

type view struct {
	spot
	words string
}

type (
	previewMsg struct {
		v     *preview
		entry changes.Entry
		text  *changes.Text // nil when the file has no lines
		err   error
	}
	previewColorsMsg struct {
		v      *preview
		path   string
		colors *changes.Colors
	}
)

// previewed is how a preview shows a file.
func (m *model) previewed() config.Diff {
	s := m.diff.Settings()
	s.Wrap, s.ScrollOff = false, 0
	return s
}

func newPreview(m *model) *preview {
	v := &preview{m: m, pane: diffpane.New(m.theme, m.previewed())}
	v.pane.SetPen(m.pen)
	return v
}

// show shows a place. One file is read at a time, so the arrow held down reads
// only some of those it passes.
func (v *preview) show(g spot, words string) tea.Cmd {
	v.want = view{g, words}
	if v.want == v.has {
		return nil
	}
	if v.has.path == g.path {
		v.aim()
		return nil
	}
	return v.load()
}

func (v *preview) clear() {
	v.want, v.has = view{}, view{}
	v.pane.Show(diffpane.Content{}, diffpane.Place{})
}

func (v *preview) load() tea.Cmd {
	if v.loading {
		return nil
	}
	v.loading = true
	ctx, _ := v.reads.begin(v.m.jobs.ctx)
	path := v.want.path
	return v.m.call(func(context.Context) tea.Msg {
		msg := previewMsg{v: v}
		msg.entry, msg.err = v.m.all.from.Read(ctx, path)
		msg.entry.Path = path
		if msg.err == nil && !msg.entry.Gone && msg.entry.Kind == git.Regular {
			msg.text, msg.err = v.m.files.Text(ctx, msg.entry.File)
		}
		return msg
	})
}

func (m *model) onPreview(msg previewMsg) tea.Cmd {
	v := msg.v
	v.loading = false
	if p, ok := m.over.(*searchPopup); !ok || p.preview != v || v.want.path == "" {
		return nil
	}
	if v.want.path != msg.entry.Path {
		return v.load()
	}
	put := diffpane.Content{Name: text.Name(msg.entry.Path), Note: entryNote(msg.entry, msg.err)}
	var colors tea.Cmd
	if msg.text != nil && msg.err == nil {
		_, known := m.files.Ready(msg.entry.File)
		put = whole(msg.entry.File, msg.text, known)
		if known == nil {
			colors = v.color(msg)
		}
	}
	v.pane.Show(put, diffpane.Place{})
	v.has = view{spot: spot{path: msg.entry.Path}}
	v.aim()
	return colors
}

func (v *preview) color(msg previewMsg) tea.Cmd {
	ctx, _ := v.reads.begin(v.m.jobs.ctx)
	return v.m.call(func(context.Context) tea.Msg {
		c, err := v.m.files.Colors(ctx, msg.entry.File)
		if err != nil || c == nil {
			return nil
		}
		return previewColorsMsg{v, msg.entry.Path, c}
	})
}

func (m *model) onPreviewColors(msg previewColorsMsg) {
	if msg.v.has.path == msg.path {
		msg.v.pane.SetColors(msg.colors.Row)
	}
}

// aim goes to the place that is wanted in the file that is there.
func (v *preview) aim() {
	v.has = v.want
	v.pane.EndFind()
	if v.want.words != "" {
		v.pane.StartFind()
		v.pane.Mark(v.want.words)
	}
	if v.want.line > 0 {
		v.pane.ToLine(v.want.line)
	} else {
		v.pane.Start()
	}
}

// changedMark is the letter for how a file changed, and false when it did not.
func (m *model) changedMark(path string) (mark text.Line, f changes.File, ok bool) {
	f, ok = m.byPath[path]
	switch f.Status {
	case git.Added:
		mark = text.Const("A ")
	case git.Deleted:
		mark = text.Const("D ")
	case git.Renamed:
		mark = text.Const("R ")
	default:
		mark = text.Const("M ")
	}
	return mark, f, ok
}
