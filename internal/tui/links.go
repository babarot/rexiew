package tui

import (
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/text"
)

// pressLink is a press on a link of a text that someone else wrote, or on none
// when dest is empty. The words of a link can say one place and go to another. So
// the first press tells where it goes, and only the second opens it. One that
// comes as soon as in a double click does not: nobody has read the address by
// then. asked is what was waited for when the press came.
func (m *model) pressLink(dest string, asked question) tea.Cmd {
	if dest == "" {
		return nil
	}
	url, ok := opens(dest)
	if !ok {
		if s := strings.ToLower(dest); strings.HasPrefix(s, "http:") || strings.HasPrefix(s, "https:") {
			return m.say(text.Const("this link is not opened: its address can pass for another one"))
		}
		return nil // no address of the web
	}
	m.hush()
	q := question{what: askOpen, id: url.String(), at: time.Now()}
	if asked.what == q.what && asked.id == q.id && q.at.Sub(asked.at) >= doublePress {
		return m.browse(url, text.Const("the link"))
	}
	return m.ask(q)
}

// opens is the address that a link opens, and false when it is not one of the web
// or does not tell plainly whose it is. A host with other letters than ASCII can
// look like one it is not, and a port with many zeros before it takes the room
// that the host is to be seen in.
func opens(dest string) (forge.Link, bool) {
	url := forge.ParseLink(dest)
	host, _ := url.Parts()
	return url, url != (forge.Link{}) && !strings.Contains(host, "%") && plainPort(host)
}

// plainPort reports whether an address up to the end of its host has no port, or
// one that is written as short as it can be.
func plainPort(host string) bool {
	_, host, _ = strings.Cut(host, "://")
	if i := strings.LastIndexByte(host, ']'); i >= 0 { // the address of IPv6 has colons too
		host = host[i:]
	}
	_, port, ok := strings.Cut(host, ":")
	if !ok {
		return true
	}
	n, err := strconv.ParseUint(port, 10, 16)
	return err == nil && n > 0 && strconv.FormatUint(n, 10) == port
}

// openHint tells where the link goes that waits for the second press.
func (m *model) openHint() hint {
	h := hint{key: text.Const("click again")}
	before := text.Const("to open ")
	if m.narrow() {
		h.key, before = text.Const("tap again:"), text.Line{}
	}
	const around = 1 + 1 + 2 // the blanks before it, in it and after it
	room := m.width - around - m.pen.Width(h.key) - m.pen.Width(before)
	h.what = text.Concat(before, m.address(forge.ParseLink(m.asking.id), room))
	return h
}

// address is url in at most w cells. Whose it is stays to be seen: what comes
// after the host goes first, and of a host that is too long the start, as its
// end tells who has it.
func (m *model) address(url forge.Link, w int) text.Line {
	host, rest := url.Parts()
	if room := w - 1; rest != "" && m.pen.Width(text.Code(host)) > room {
		return text.Concat(m.pen.CutStart(text.Code(host), room), text.Const("…"))
	}
	if rest == "" {
		return m.pen.CutStart(text.Code(host), w)
	}
	return m.cut(url.Line(), w)
}

// copyPicked copies the text that is chosen when the mouse is released. A drag
// that ends in another way copies nothing.
func (m *model) copyPicked() tea.Cmd {
	if m.over != nil {
		return nil
	}
	take := m.diff.Picked
	if m.pr.open {
		take = m.pr.pane.Picked
	}
	s, lost := take()
	switch {
	case lost:
		return m.say(text.Const("not copied: the text has changed, choose it again"))
	case s == "":
		return nil
	}
	m.unask()
	return tea.Batch(tea.SetClipboard(s),
		m.say(text.Concat(text.Const("copied "), plural(len([]rune(s)), text.Const(" char"), text.Const(" chars")))))
}
