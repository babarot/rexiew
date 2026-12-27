package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/send"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

const (
	agentsWidth = 72 // columns of the list of agents, with its frame
	// lookFirst is how long the agents have to be in the list before anything
	// sends to one of them. What was on its way when they came was for
	// something else.
	lookFirst = 400 * time.Millisecond
	// maxNumber is the last agent that has a key of its own.
	maxNumber = 9
)

// agentsPopup is the list of agents to send to. It stays as it was when it was
// opened, so that no row moves away under a finger; a paste looks at the agent
// once more.
type agentsPopup struct {
	pickList
	m      *model
	choice send.Choice
	known  bool      // the answer is there
	unsure bool      // there can be others
	since  time.Time // when the agents came
	// typing is set by a key that is none of the list: whoever presses that
	// writes, and does not look at the list. No key sends then until one asks
	// for the list again.
	typing bool

	width, height int
}

func (m *model) openAgents() *agentsPopup {
	p := &agentsPopup{m: m}
	m.openPopup(p)
	return p
}

// take shows the agents there are.
func (p *agentsPopup) take(c send.Choice, unsure bool) {
	p.choice, p.known, p.unsure, p.since = c, true, unsure, time.Now()
	p.n, p.at = len(c.Options), c.Cursor(p.m.out.last)
}

func (p *agentsPopup) keys() keymap.Place { return keymap.InPopup }

func (p *agentsPopup) hints() []hint {
	out := []hint{p.m.hint(keymap.Escape, p.keys(), text.Const("close"))}
	n := min(len(p.choice.Options), maxNumber)
	if p.m.narrow() || n == 0 {
		return out
	}
	enter := p.m.hint(keymap.Enter, p.keys(), p.m.tapWords(text.Const("send"), text.Const("tap again to send")))
	enter.target = pickPlace{}
	pick := hint{key: text.Const("1"), what: text.Const("pick")}
	if n > 1 {
		pick.key = text.Concat(text.Const("1-"), text.Int(n))
	}
	return append([]hint{enter, pick}, out...)
}

func (p *agentsPopup) do(a keymap.Action) tea.Cmd {
	p.clicks.stop()
	switch a {
	case keymap.Escape, keymap.Quit:
		p.m.closePopup()
	case keymap.Enter:
		return p.pick(p.at)
	default:
		if !move(p, a) {
			p.typing = a != keymap.SendTo
		}
	}
	return nil
}

// number is the agent that a key with a digit is for, counted from one.
func number(key string) (int, bool) {
	if len(key) != 1 || key[0] < '1' || key[0] > '0'+maxNumber {
		return 0, false
	}
	return int(key[0] - '0'), true
}

func (p *agentsPopup) pick(n int) tea.Cmd {
	switch {
	case p.typing:
		return p.m.say(text.Concat(text.Const("not sent: "), p.m.keyFor(keymap.SendTo, text.Const("pick an agent"))))
	case !p.known || n >= len(p.choice.Options):
		return nil
	case p.early():
		return p.m.say(text.Concat(text.Const("press again to send to "), p.choice.Options[n].Name()))
	}
	p.m.closePopup()
	return p.m.sendTo(p.choice.Options[n].Agent)
}

func (p *agentsPopup) early() bool { return time.Since(p.since) < lookFirst }

// sendTo is deliver for an agent that was picked. Whether it is at a prompt is
// looked at right before the paste, as it can have been answered since.
func (m *model) sendTo(a send.Agent) tea.Cmd {
	switch {
	case m.out.busy():
		return m.say(text.Const("a send runs"))
	case m.set.Len() == 0:
		return m.say(text.Const("no comments yet"))
	}
	m.out.by = m.settings.Agent
	return m.deliver(a)
}

func (p *agentsPopup) Page(n int) { p.Down(n * max(p.height-1, 1)) }

func (p *agentsPopup) HalfPage(n int) { p.Down(n * max(p.height/2, 1)) }

// wheel leaves the agent that is chosen while the list is new: a wheel that still
// runs was for what is below.
func (p *agentsPopup) wheel(target any) wheeled {
	if !p.known || p.early() {
		return listWheel(func(int) tea.Cmd { return nil })
	}
	return p.pickList.wheel(target)
}

func (p *agentsPopup) press(h draw.Hit) (tea.Cmd, bool) {
	t, ok := h.Target.(pickTarget)
	if !ok {
		p.clicks.stop()
		return nil, false
	}
	p.typing = false // whoever presses a row looks at it
	if p.early() && p.clicks.waits(t.n) {
		return p.pick(t.n), false // the next click sends
	}
	cmd, second := p.clicks.click(t.n)
	if second {
		return p.pick(t.n), false
	}
	p.at = t.n
	return cmd, false
}

func (p *agentsPopup) widest() int { return agentsWidth }

func (p *agentsPopup) need(w int) int { return len(p.notes(w)) + len(p.choice.Options) }

// place on a narrow screen is a quarter down it, where a thumb reaches.
func (p *agentsPopup) place(rows int) (area, bool) {
	if !p.m.narrow() {
		return area{}, false
	}
	high := p.need(p.m.width-2) + 2
	y := max(min(rows/4, rows-high), min(1, rows))
	return area{0, y, p.m.width, min(high, rows-y)}, true
}

func (p *agentsPopup) arrange(w, h int) {
	p.width, p.height = max(w, 0), max(h, 0)
	p.size(p.height - len(p.shownNotes()))
}

// notes are what there is to know before one picks, for a popup that is w
// columns wide inside.
func (p *agentsPopup) notes(w int) []text.Line {
	if !p.known {
		return []text.Line{text.Const("looking for the agents…")}
	}
	var out []text.Line
	add := func(t text.Line) { out = append(out, p.m.pen.WrapWords(t, max(w-2, 1))...) }
	if p.choice.NoneInside {
		add(text.Const("No agent works in this repository. These are the others in this session."))
	}
	if p.unsure {
		add(text.Const("Rex did not tell of all agents: there can be others."))
	}
	if len(out) > 0 {
		out = append(out, text.Line{})
	}
	return out
}

// shownNotes are the notes, unless they leave no room for the agents.
func (p *agentsPopup) shownNotes() []text.Line {
	notes := p.notes(p.width)
	if p.known && p.height < len(notes)+min(2, len(p.choice.Options)) {
		return nil
	}
	return notes
}

func (p *agentsPopup) view() ([]draw.Run, []draw.Line, draw.Places) {
	words := text.Const("send to which agent?")
	if !p.m.narrow() {
		words = text.Concat(text.Const("send "), p.m.count(p.m.set.Len()), text.Const(" to which agent?"))
		if p.m.settings.Agent.SubmitAfterSend {
			words = text.Concat(words, text.Const(" enter is pressed there"))
		}
	}
	var lines []draw.Line
	for _, t := range p.shownNotes() {
		lines = append(lines, p.m.noteRow(t))
	}
	rows, places := p.m.viewPicks(&p.pickList, p.width, len(lines), p.row, p.m.noteRow)
	return p.m.popupTitle(words), append(lines, rows...), places
}

func (p *agentsPopup) row(n int) draw.Line {
	o := p.choice.Options[n]
	on, mark := p.m.rowOn(n == p.at)
	var runs []draw.Run
	add := func(t text.Line, s draw.Style) {
		s.Ground = on.Ground
		runs = append(runs, draw.Run{Text: t, Style: s})
	}
	number := text.Const(" ")
	if n < maxNumber {
		number = text.Int(n + 1)
	}
	add(mark, draw.Style{Ink: on.Frame, Bold: true})
	add(text.Concat(number, text.Const("  ")), draw.Style{Ink: on.Faint})
	add(o.Name(), draw.Style{Ink: on.Text, Bold: true})
	if p.clicks.waits(n) {
		add(text.Const("  tap again to send"), draw.Style{Ink: on.Comment, Bold: true})
	}
	about := text.Const("  ")
	if app := o.AppBeside(); app != (text.Line{}) && !p.m.narrow() {
		about = text.Concat(about, app, text.Const(" · "))
	}
	about = text.Concat(about, o.StateWords())
	if tab := o.TabName(); tab != (text.Line{}) {
		about = text.Concat(about, text.Const(" · "), tab)
	}
	ink := on.Faint
	if o.State == send.Blocked {
		ink = on.Modified
	}
	add(about, draw.Style{Ink: ink})
	if o.ID == p.m.out.last {
		add(text.Const("  last used"), draw.Style{Ink: on.Comment})
	}
	if o.Beside {
		add(text.Const("  opened beside"), draw.Style{Ink: on.Comment})
	}
	if o.Where == send.Unknown {
		add(text.Const("  folder unknown"), draw.Style{Ink: on.Modified})
	}
	return p.m.fullRow(on, p.width, runs...)
}
