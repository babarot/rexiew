package tui

import (
	"image/color"
	"slices"
	"strings"

	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/match"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/theme"
)

const (
	searchWidth = 120 // columns, with the frame
	// searchFixed are the rows of the popup besides the list and the file: the
	// line to write in, the rule below it, and the one with the name.
	searchFixed = 3
	// numberWidth is the column of the line numbers.
	numberWidth = 6
)

func (p *searchPopup) widest() int { return searchWidth }

func (p *searchPopup) need(int) int { return everyRow }

// place is most of the screen: a list, and enough of a file to know it by.
func (p *searchPopup) place(rows int) (area, bool) {
	if p.m.narrow() {
		return area{0, min(1, rows), p.m.width, max(rows-1, 0)}, true
	}
	w := min(p.widest(), p.m.width-8)
	y := min(2, rows)
	return area{(p.m.width - w) / 2, y, w, max(rows-y-1, 0)}, true
}

func (p *searchPopup) arrange(w, h int) {
	p.width = max(w, 0)
	rest := max(h-searchFixed, 0)
	p.room = max(min(3, rest), rest/2)
	p.below = rest - p.room
	p.field.SetSize(p.entryWidth(), 1)
	p.preview.pane.SetSize(max(p.width-2, 0), p.below, true)
	p.fit()
}

func (p *searchPopup) entryWidth() int {
	chips, _ := p.chips()
	return max(p.width-2-2-2-chips.Width(), 1)
}

// cursor is where the terminal's cursor is to be, inside of the frame.
func (p *searchPopup) cursor() draw.Point {
	return draw.Point{X: min(3+p.entry.cursor(), max(p.width-1, 0))}
}

// searchRow is a row of the list: what can be chosen, or the name of the file
// that the rows below it are of.
type searchRow struct {
	n    int
	head bool
}

func (p *searchPopup) rows() []searchRow {
	out := make([]searchRow, 0, p.len()+8)
	for n := range p.len() {
		if p.code && (n == 0 || p.hits[n-1].Path != p.hits[n].Path) {
			out = append(out, searchRow{n, true})
		}
		out = append(out, searchRow{n: n})
	}
	return out
}

// shown is how many rows of the list there is room for. The last row tells how
// many more there are, and that the search did not get to the end.
func (p *searchPopup) shown(rows int) int {
	if p.room > 1 && (rows > p.room || rows > 0 && p.early() != (text.Line{})) {
		return p.room - 1
	}
	return p.room
}

// fit keeps what is chosen in sight, with the name of its file above it.
func (p *searchPopup) fit() {
	rows := p.rows()
	at := max(slices.Index(rows, searchRow{n: p.at}), 0)
	head := at
	if at > 0 && rows[at-1].head {
		head--
	}
	p.sight.KeepBoth(len(rows), p.shown(len(rows)), head, at)
}

// chips are the two kinds of search with what each found.
func (p *searchPopup) chips() (draw.Line, draw.Places) {
	in := p.m.theme.Plain
	chip := func(code bool, name text.Line, n int, more bool) draw.Label {
		ink := in.Faint
		if p.code == code {
			ink = in.Frame
		}
		t := text.Concat(name, text.Const(" "), text.Int(n))
		if more {
			t = text.Concat(t, text.Const("+"))
		}
		return draw.Label{Run: draw.Run{Text: t, Style: draw.Style{Ink: ink, Ground: in.Ground, Bold: p.code == code}}, Target: modePlace{code}}
	}
	return p.m.pen.Labels(chip(false, text.Const("files"), p.allFiles, p.left > 0 || p.namesErr != nil),
		draw.Label{Run: draw.Run{Text: text.Const(" │ "), Style: draw.Style{Ink: p.m.theme.Border, Ground: in.Ground}}},
		chip(true, text.Const("code"), len(p.hits), p.ended != git.SearchedAll || p.codeErr != nil))
}

func (p *searchPopup) help() text.Line {
	switch narrow := p.m.narrow(); {
	case p.code && narrow:
		return text.Const("text in the files")
	case p.code:
		return text.Const("text in any file of the repository")
	case narrow:
		return text.Const("a file, or file:line")
	}
	return text.Const("a file name, or a file and a line (cart.go:31)")
}

func (p *searchPopup) view() ([]draw.Run, []draw.Line, draw.Places) {
	in, m := p.m.theme.Plain, p.m
	rule := func(t text.Line) draw.Line {
		return m.padded(m.pen.Fit(m.pen.Line(draw.Run{Text: t, Style: draw.Style{Ink: m.theme.Border, Ground: in.Ground}}), max(p.width-2, 0), in.Ground), p.width)
	}
	dashes := text.Const("─").Repeat(max(p.width-2, 0))

	chips, places := p.chips()
	w := p.entryWidth()
	places = places.Move(1+2+w+2, 0)
	prompt := m.pen.Line(draw.Run{Text: text.Const("› "), Style: draw.Style{Ink: in.Frame, Ground: in.Ground, Bold: true}})
	lines := []draw.Line{m.pen.Fit(m.padded(draw.Join(prompt, p.entry.view(m.pen, in, m.theme.Chosen, w, p.help()), draw.Blank(2, in.Ground), chips), p.width), p.width, in.Ground), rule(dashes)}
	places = append(places, draw.Place{X: 3, W: w, H: 1, Target: filterTarget{}})

	rows, at := p.list()
	places = append(places, at.Move(0, len(lines))...)
	lines = append(lines, rows...)

	name := text.Const("nothing to show")
	if p.preview.has.path != "" {
		name = text.Name(p.preview.has.path)
	}
	name = m.cut(name, max(p.width-6, 1))
	lines = append(lines, m.padded(m.pen.Fit(m.pen.Line(
		draw.Run{Text: text.Const("─ "), Style: draw.Style{Ink: m.theme.Border, Ground: in.Ground}},
		draw.Run{Text: name, Style: draw.Style{Ink: in.Faint, Ground: in.Ground}},
		draw.Run{Text: text.Concat(text.Const(" "), dashes.Slice(0, len("─")*max(p.width-2-3-m.pen.Width(name), 0))), Style: draw.Style{Ink: m.theme.Border, Ground: in.Ground}}),
		max(p.width-2, 0), in.Ground), p.width))

	places = append(places, draw.Place{Y: len(lines), W: p.width, H: p.below, Target: previewPlace{}})
	for _, l := range p.preview.pane.View().Lines {
		lines = append(lines, m.padded(l, p.width))
	}
	return m.popupTitle(text.Const("search")), lines, places
}

// list draws the rows in sight, and blank ones up to where the file begins.
func (p *searchPopup) list() (lines []draw.Line, places draw.Places) {
	rows := p.rows()
	end := min(p.sight.Top+p.shown(len(rows)), len(rows))
	for _, r := range rows[min(p.sight.Top, end):end] {
		var l draw.Line
		switch {
		case r.head:
			l = p.head(r.n)
		case p.code:
			l = p.hit(r.n)
		default:
			l = p.file(r.n)
		}
		if !r.head {
			places = append(places, draw.Place{Y: len(lines), W: p.width, H: 1, Target: pickTarget{r.n}})
		}
		lines = append(lines, p.m.padded(l, p.width))
	}
	foot := p.early()
	if more := len(rows) - end; more > 0 {
		if foot != (text.Line{}) {
			foot = text.Concat(foot, text.Const(" · "))
		}
		foot = text.Concat(foot, text.Const("… "), text.Int(more), text.Const(" more"))
	}
	if len(rows) > 0 && foot != (text.Line{}) && len(lines) < p.room {
		for len(lines) < p.shown(len(rows)) {
			lines = append(lines, draw.Line{})
		}
		lines = append(lines, p.m.faintRow(foot))
	}
	if t := p.nothing(); len(rows) == 0 && p.room > 0 && t != (text.Line{}) {
		lines = append(lines, p.m.faintRow(t))
	}
	for len(lines) < p.room {
		lines = append(lines, draw.Line{})
	}
	return lines, places
}

// early tells that there can be more lines than those that were found.
func (p *searchPopup) early() text.Line {
	switch {
	case !p.code && p.namesErr != nil:
		return text.Concat(text.Const("not all files are known: "), text.Clean(p.namesErr.Error()).Line())
	case !p.code || p.codeLate:
	case p.codeErr != nil:
		return text.Concat(text.Const("the search failed: "), text.Clean(p.codeErr.Error()).Line())
	case p.ended == git.RanOutOfTime:
		return text.Const("ended after 2 s: there can be more")
	case p.ended == git.FoundMost:
		return text.Concat(text.Const("only the first "), text.Int(searchMost), text.Const(" lines"))
	case p.ended == git.CouldNotReadAll:
		return text.Const("some files could not be read")
	}
	return text.Line{}
}

// nothing is why the list is empty.
func (p *searchPopup) nothing() text.Line {
	switch {
	case p.code && p.codeErr != nil:
		return text.Concat(text.Const("could not search: "), text.Clean(p.codeErr.Error()).Line())
	case !p.code && p.namesErr != nil:
		return text.Concat(text.Const("could not list the files: "), text.Clean(p.namesErr.Error()).Line())
	case p.code && strings.TrimSpace(p.text()) == "":
		return text.Line{}
	case p.late() || p.code && !p.codeEnds:
		return text.Const("searching…")
	case p.code && p.ended != git.SearchedAll:
		return text.Const("none found, but some files could not be read")
	case p.code:
		return text.Const("no matches in the files as they are now")
	case p.left > 0:
		return text.Concat(text.Const("no match among the first "), draw.Grouped(len(p.names)), text.Const(" files"))
	}
	return text.Const("no files match")
}

// marks begins a row: whether it is chosen, and how its file changed.
func (p *searchPopup) marks(on theme.Surface, chosen bool, path string) []draw.Run {
	lead := text.Const(" ")
	if chosen {
		lead = text.Const("▎")
	}
	out := []draw.Run{{Text: lead, Style: draw.Style{Ink: on.Frame, Ground: on.Ground, Bold: true}}}
	mark, f, ok := p.m.changedMark(path)
	if !ok {
		return append(out, draw.Run{Text: text.Const("  "), Style: draw.Style{Ground: on.Ground}})
	}
	ink := on.Modified
	switch {
	case f.Old.ID == "":
		ink = on.Added
	case f.New.ID == "":
		ink = on.Deleted
	}
	return append(out, draw.Run{Text: mark, Style: draw.Style{Ink: ink, Ground: on.Ground, Bold: true}})
}

// file is the row of a file: its name with what was written marked, and how
// much it changed.
func (p *searchPopup) file(n int) draw.Line {
	f, on, m := p.files[n], p.m.theme.Plain, p.m
	chosen := n == p.at
	if chosen {
		on = m.theme.Selected
	}
	style := func(ink color.Color, bold bool) draw.Style {
		return draw.Style{Ink: ink, Ground: on.Ground, Bold: bold}
	}
	name := text.Name(f.path)
	runs := p.marks(on, chosen, f.path)
	if name.String() != f.path { // quoted, so the bytes are others
		runs = append(runs, draw.Run{Text: name, Style: style(on.Text, chosen)})
	} else {
		for at := 0; at < len(f.path); {
			mark := slices.Contains(f.marks, at)
			end := at + 1
			for end < len(f.path) && (slices.Contains(f.marks, end) == mark || f.path[end]&0xc0 == 0x80) {
				end++
			}
			s := style(on.Text, chosen)
			if mark {
				s = style(on.Modified, true)
			}
			runs = append(runs, draw.Run{Text: name.Slice(at, end), Style: s})
			at = end
		}
	}
	var tail []draw.Run
	if f.line > 0 {
		tail = append(tail, draw.Run{Text: text.Concat(text.Const("line "), text.Int(f.line), text.Const("  ")), Style: style(on.Faint, false)})
	}
	if c, ok := m.byPath[f.path]; ok {
		if word := listed(c).Word; word != (text.Line{}) {
			tail = append(tail, draw.Run{Text: word, Style: style(on.Faint, false)})
		} else {
			tail = append(tail, draw.Run{Text: text.Concat(text.Const("+"), text.Int(c.Added)), Style: style(on.Added, false)},
				draw.Run{Text: text.Concat(text.Const(" -"), text.Int(c.Deleted)), Style: style(on.Deleted, false)})
		}
	}
	w := max(p.width-2, 0)
	right := m.pen.Line(tail...)
	if right.Width()+8 > w {
		right = draw.Line{}
	}
	left := m.pen.Fit(m.pen.Line(runs...), max(w-right.Width()-1, 0), on.Ground)
	return m.pen.Fit(draw.Join(left, draw.Blank(1, on.Ground), right), w, on.Ground)
}

// head is the name of the file that the lines below it are of, and how many of
// them there are.
func (p *searchPopup) head(n int) draw.Line {
	in, path, count := p.m.theme.Plain, p.hits[n].Path, 0
	for _, h := range p.hits[n:] {
		if h.Path != path {
			break
		}
		count++
	}
	right := p.m.pen.Line(draw.Run{Text: text.Concat(text.Const("  "), text.Int(count)), Style: draw.Style{Ink: in.Faint, Ground: in.Ground}})
	left := p.m.pen.Line(append(p.marks(in, false, path), draw.Run{Text: text.Name(path), Style: draw.Style{Ink: in.Text, Ground: in.Ground, Bold: true}})...)
	return draw.Join(p.m.pen.Fit(left, min(left.Width(), max(p.width-2-right.Width(), 0)), in.Ground), right)
}

// hit is a line of code that was found. The start of a long one is left out, so
// that the words are in sight.
func (p *searchPopup) hit(n int) draw.Line {
	h, on, m := p.hits[n], p.m.theme.Plain, p.m
	fill, lead := m.theme.Match, text.Const(" ")
	if n == p.at {
		on, fill, lead = m.theme.Selected, m.theme.MatchCursor, text.Const("▎")
	}
	number := text.Int(h.Line)
	number = text.Concat(text.Const(" ").Repeat(numberWidth-m.pen.Width(number)), number, text.Const("  "))
	head := m.pen.Line(draw.Run{Text: lead, Style: draw.Style{Ink: on.Frame, Ground: on.Ground, Bold: true}},
		draw.Run{Text: number, Style: draw.Style{Ink: on.Faint, Ground: on.Ground}})

	// The blanks at the start tell nothing here, neither of the line nor of the
	// words.
	src, words := strings.TrimLeft(h.Text, " \t"), strings.TrimLeft(p.text(), " \t")
	line, cut := text.Code(src), h.Cut
	room := max(p.width-2-head.Width(), 1)
	if at := match.Index(src, words); at >= 0 {
		from := m.pen.Width(text.Code(src[:at]))
		to := from + m.pen.Width(text.Code(src[at:at+len(words)]))
		if to > room {
			part := m.pen.Part(line, max(from-room/3, 0), from+room)
			line, cut = line.Slice(part.Start, part.End), true
		}
	}
	if cut {
		line = text.Concat(text.Const("…"), line)
	}
	l := m.pen.Line(draw.Run{Text: line, Style: draw.Style{Ink: on.Text, Ground: on.Ground}})
	return m.pen.Fit(draw.Join(head, diffpane.MarkWords(m.pen, l, words, fill, n == p.at)), max(p.width-2, 0), on.Ground)
}
