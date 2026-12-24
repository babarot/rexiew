package prpane

import (
	"image/color"
	"slices"
	"strings"

	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
)

// info is the pane with what the forge keeps about a pull request beside what
// people wrote: who reviews it, its labels and so on. It has no cursor, as there
// is nothing to do there but to open some of it.
type info struct {
	width, height int
	top           int
}

// fact is one kind of it, with its name.
type fact struct {
	name   text.Line
	rows   []factRow
	target any // of the name
}

// factRow is a row of a fact, and at its end how that stands.
type factRow struct {
	draw.Line
	state  draw.Line
	target any
}

type (
	// leadsTarget is something with an address of its own.
	leadsTarget struct {
		url  forge.Link
		what text.Line
	}
	// changesTarget is how much is changed.
	changesTarget struct{}
)

// Leading is the address that is opened by a press that Leads, and what is there.
func Leading(h draw.Hit) (url forge.Link, what text.Line) {
	t, _ := h.Target.(leadsTarget)
	return t.url, t.what
}

func leads(url forge.Link, what text.Line) any {
	if url == (forge.Link{}) {
		return nil
	}
	return leadsTarget{url, what}
}

// facts are what is known, in rows of at most w cells. What is always there to be
// looked for says so when there is none, and the rest is left out then.
func (p *Pane) facts(w int) []fact {
	in, now := p.theme.Plain, p.ready.PR.Info
	w = max(w, 0)
	run := func(t text.Line, ink color.Color) draw.Run {
		return draw.Run{Text: t, Style: draw.Style{Ink: ink, Ground: in.Ground}}
	}
	row := func(target any, state draw.Line, runs ...draw.Run) factRow {
		l, room := p.pen.Line(runs...), w
		if state.Width() > 0 {
			room = max(w-1-state.Width(), 0)
		}
		return factRow{Line: p.pen.Fit(l, min(l.Width(), room), in.Ground), state: state, target: target}
	}
	// In italics, as nothing of the forge is.
	ours := func(t text.Line) factRow {
		r := run(t, in.Faint)
		r.Italic = true
		return row(nil, draw.Line{}, r)
	}
	missing := text.Const("none")
	if p.infoUnread() {
		missing = text.Const("not read")
	}
	var out []fact
	add := func(name text.Line, always bool, target any, rows ...factRow) {
		if len(rows) == 0 && always {
			rows = append(rows, ours(missing))
		}
		if len(rows) > 0 {
			out = append(out, fact{name, rows, target})
		}
	}

	var rows []factRow
	for _, r := range now.Reviewers {
		mark, ink, word := p.reviewState(r, w)
		sign := run(text.Concat(mark, text.Const(" ")), ink)
		sign.Bold = true
		rows = append(rows, row(leads(r.URL, text.Const("the reviewer")), p.pen.Line(run(word, in.Faint)), sign, run(r.Name, in.Text)))
	}
	add(text.Const("Reviewers"), true, nil, rows...)

	rows = nil
	for _, a := range now.Assignees {
		rows = append(rows, row(leads(a.URL, text.Const("the assignee")), draw.Line{}, run(a.Name, in.Text)))
	}
	add(text.Const("Assignees"), true, nil, rows...)

	rows = nil
	for _, l := range p.labels(now.Labels, w) {
		rows = append(rows, factRow{Line: l})
	}
	add(text.Const("Labels"), true, nil, rows...)

	rows = nil
	if m := now.Milestone; m != (forge.Milestone{}) {
		var due draw.Line
		if !m.Due.IsZero() {
			// It is a day and no moment: here it could be the day before.
			day, layout := m.Due.UTC(), "Jan 2"
			if day.Year() != p.now.Year() {
				layout = "Jan 2, 2006"
			}
			due = p.pen.Line(run(text.Concat(text.Const("due "), text.Clean(day.Format(layout)).Line()), in.Faint))
		}
		rows = append(rows, row(leads(m.URL, text.Const("the milestone")), due, run(m.Title, in.Text)))
	}
	add(text.Const("Milestone"), false, nil, rows...)

	rows = nil
	for _, i := range now.Closes {
		rows = append(rows, row(leads(i.URL, text.Const("the issue")), draw.Line{}, run(text.Concat(i.Name, text.Const(" ")), in.Heading), run(i.Title, in.Text)))
	}
	add(text.Const("Closes"), false, nil, rows...)

	rows = nil
	if s := now.Size; s.Files > 0 {
		rows = append(rows, row(changesTarget{}, draw.Line{}, run(count(s.Files, text.Const(" file"), text.Const(" files")), in.Text),
			run(text.Concat(text.Const("  +"), draw.Grouped(s.Added)), in.Added), run(text.Concat(text.Const(" -"), draw.Grouped(s.Deleted)), in.Deleted)))
	}
	if n := now.Size.Commits; n > 0 {
		rows = append(rows, row(changesTarget{}, draw.Line{}, run(count(n, text.Const(" commit"), text.Const(" commits")), in.Text)))
	}
	if !now.Updated.IsZero() {
		age := draw.Age(now.Updated, p.now)
		if age != text.Const("now") {
			age = text.Concat(age, text.Const(" ago"))
		}
		rows = append(rows, row(nil, draw.Line{}, run(text.Concat(text.Const("updated "), age), in.Faint)))
	}
	add(text.Const("Changes"), p.infoUnread(), changesTarget{}, rows...)
	if p.infoPartly() {
		out = append(out, fact{text.Const("Not read"), []factRow{ours(text.Const("some of this"))}, nil})
	}
	return out
}

func count(n int, one, many text.Line) text.Line {
	if n == 1 {
		many = one
	}
	return text.Concat(draw.Grouped(n), many)
}

// infoUnread reports whether what is not there may only not have been read.
func (p *Pane) infoUnread() bool {
	return slices.Contains(p.ready.PR.Unread, forge.PartInfo)
}

// infoPartly reports whether some of it was read, and some was not.
func (p *Pane) infoPartly() bool {
	i := p.ready.PR.Info
	return p.infoUnread() && (len(i.Reviewers)+len(i.Assignees)+len(i.Labels)+len(i.Closes) > 0 ||
		i.Milestone != forge.Milestone{} || i.Size != forge.Size{} || !i.Updated.IsZero())
}

// reviewState is how a reviewer stands, for a row of w cells. The last answer of
// one who is asked again still counts, so it is told, and that another is waited
// for when there is room for that beside the whole name.
func (p *Pane) reviewState(r forge.Reviewer, w int) (mark text.Line, ink color.Color, word text.Line) {
	in := p.theme.Plain
	mark, ink, word = text.Const("◌"), in.Faint, text.Const("commented")
	switch r.Says {
	case forge.Approved:
		mark, ink, word = text.Const("✓"), in.Added, text.Const("approved")
	case forge.ChangesRequested:
		mark, ink, word = text.Const("✗"), in.Deleted, text.Const("changes")
	}
	over := p.ready.PR.State == forge.Merged || p.ready.PR.State == forge.Closed
	switch {
	case !r.Waiting:
	case over && r.Says == forge.NoDecision:
		return text.Const("-"), in.Faint, text.Const("no review")
	case over: // nobody waits any more
	case r.Says == forge.NoDecision:
		return text.Const("●"), in.Modified, text.Const("waiting")
	default:
		mark, ink = text.Const("●"), in.Modified
		if both := text.Concat(word, text.Const(", waiting")); 2+p.pen.Width(r.Name)+1+p.pen.Width(both) <= w {
			word = both
		}
	}
	return mark, ink, word
}

// labels are the labels one after another, in rows of at most w cells. Each has a
// ground, so that a name cannot pass for words of rexiew.
func (p *Pane) labels(all []forge.Label, w int) []draw.Line {
	var out []draw.Line
	for _, l := range all {
		look := p.theme.Label(l.Color)
		style := draw.Style{Ink: look.Text, Ground: look.Ground}
		name := p.pen.Line(draw.Run{Text: l.Name, Style: style})
		name = p.pen.Fit(name, min(name.Width(), max(w-2, 0)), look.Ground)
		chip := draw.Join(draw.Blank(1, look.Ground), name, draw.Blank(1, look.Ground))
		if n := len(out) - 1; n >= 0 && out[n].Width()+1+chip.Width() <= w {
			out[n] = draw.Join(out[n], draw.Blank(1, p.theme.Plain.Ground), chip)
			continue
		}
		out = append(out, chip)
	}
	return out
}

// SetInfoSize gives the pane its size, inside of its frame, with the scrollbar.
func (p *Pane) SetInfoSize(width, height int) {
	p.info.width, p.info.height = max(width, 0), max(height, 0)
}

// stateBy is where the end of a row is in a pane that is wide, as below the text.
// Further away nobody sees whose state it is.
const stateBy = 40

// infoRows are the rows of the pane: each name, and what there is below it.
func (p *Pane) infoRows() []factRow {
	if p.ready == nil {
		return nil
	}
	in := p.theme.Plain
	w := max(p.info.width-2, 0) // less a blank before it, and the scrollbar
	var out []factRow
	add := func(l draw.Line, target any) {
		out = append(out, factRow{Line: draw.Join(draw.Blank(1, in.Ground), l), target: target})
	}
	for n, f := range p.facts(w) {
		if n > 0 {
			out = append(out, factRow{})
		}
		add(p.pen.Line(draw.Run{Text: f.name, Style: draw.Style{Ink: in.Heading, Ground: in.Ground, Bold: true}}), f.target)
		for _, r := range f.rows {
			if r.state.Width() > 0 {
				at := max(min(w, stateBy)-r.state.Width(), r.Width()+1)
				r.Line = draw.Join(p.pen.Fit(r.Line, min(at, w-r.state.Width()), in.Ground), r.state)
			}
			add(r.Line, r.target)
		}
	}
	return out
}

func (p *Pane) infoBar(rows int) draw.Bar {
	b := draw.Bar{Top: p.info.top, Room: p.info.height, Total: rows}
	b.Top = b.To(b.Top) // there can be fewer than before
	return b
}

// ScrollInfo scrolls the pane n rows down, or up when n is below 0.
func (p *Pane) ScrollInfo(n int) {
	b := p.infoBar(len(p.infoRows()))
	p.info.top = b.To(b.Top + n)
}

// PressInfo does what a press at a place of the last InfoView asks for.
func (p *Pane) PressInfo(h draw.Hit) Did {
	switch h.Target.(type) {
	case barTarget:
		p.info.top = p.infoBar(len(p.infoRows())).Press(h)
		return Scrolled
	case leadsTarget:
		return Leads
	case changesTarget:
		return Compares
	}
	return Nothing
}

// InfoTitle is the title of the pane.
func (p *Pane) InfoTitle() []draw.Run {
	in := p.theme.Plain
	return []draw.Run{{Text: text.Const("info"), Style: draw.Style{Ink: in.Heading, Ground: in.Ground, Bold: true}}}
}

// InfoView draws the pane.
func (p *Pane) InfoView() draw.View {
	rows := p.infoRows()
	return p.pen.Rows(p.infoBar(len(rows)), p.info.width, p.theme, barTarget{}, func(n, _ int) (draw.Line, any) {
		return rows[n].Line, rows[n].target
	})
}

// nameRoom is how wide the names are where what they are of stands beside them.
const nameRoom = 11

// info is the same in the text of a narrow screen: folded into the heading of a
// section, and unfolded a row for each with its name.
func (w *writer) info(room int) {
	w.gap("info")
	if !w.band(room, informed, text.Const("Info"), w.p.infoTally()) {
		return
	}
	w.part = "info"
	names := min(nameRoom, w.width/2)
	for _, f := range w.p.facts(w.width - names) {
		name := w.p.pen.Fit(w.p.pen.Line(w.run(text.Clean(strings.ToLower(f.name.String())).Line(), w.on.Faint)), names, w.on.Ground)
		for _, r := range f.rows {
			l := r.Line
			if r.state.Width() > 0 {
				l = draw.Join(l, draw.Blank(1, w.on.Ground), r.state)
			}
			var acts draw.Places
			if r.target != nil {
				acts = draw.Places{{X: w.indent + names, W: l.Width(), H: 1, Target: r.target, Small: true}}
			}
			w.wide(draw.Join(draw.Blank(w.indent, w.on.Ground), name, l), draw.Line{}, text.Line{}, acts, nil)
			name = draw.Blank(names, w.on.Ground)
		}
	}
}

// infoTally is what of it is told while it is folded.
func (p *Pane) infoTally() []draw.Run {
	in, now := p.theme.Bar, p.ready.PR.Info
	no, yes := 0, 0
	for _, r := range now.Reviewers {
		switch r.Says {
		case forge.ChangesRequested:
			no++
		case forge.Approved:
			yes++
		}
	}
	var out []draw.Run
	add := func(t text.Line, ink color.Color, bold bool) {
		if len(out) > 0 {
			t = text.Concat(text.Const(" "), t)
		}
		out = append(out, draw.Run{Text: t, Style: draw.Style{Ink: ink, Bold: bold}})
	}
	if no > 0 {
		add(text.Concat(text.Const("✗"), text.Int(no)), in.Deleted, true)
	}
	if yes > 0 {
		add(text.Concat(text.Const("✓"), text.Int(yes)), in.Added, true)
	}
	if n := len(now.Labels); n > 0 {
		add(count(n, text.Const(" label"), text.Const(" labels")), in.Faint, false)
	}
	switch {
	case p.infoPartly():
		rest := text.Const("not all read")
		if len(out) > 0 {
			rest = text.Concat(text.Const(", "), rest)
		}
		out = append(out, draw.Run{Text: rest, Style: draw.Style{Ink: in.Faint}})
	case p.infoUnread():
		add(text.Const("not read"), in.Faint, false)
	}
	return out
}
