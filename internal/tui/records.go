package tui

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/logging"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

// records is what is known of the comments that were sent. They have a set and
// a file of their own: what is in the set of the comments is what the next send
// has. They are followed to their lines together with those, by the same reads,
// and comments.revision and comments.lost are for both.
type records struct {
	store Records
	set   *comment.Set
	// page is those of the file on the screen.
	page *comment.Page

	saving, retrying bool
	told             string // the last failure the user was told of

	// dismissed are the comments that the user dismissed, with how many replies
	// were seen then. One is back when it got another meanwhile.
	dismissed map[string]int
	// news is what was last said of replies, which may give way to the next.
	news text.Line
	// loaded tells that the file was read. What was in it then is no news.
	loaded    bool
	unnoticed unnoticed
}

type (
	// sentLoadedMsg is what was in the file at the start, or when another
	// rexiew changed it.
	sentLoadedMsg loadedMsg
	sentSavedMsg  loadedMsg
	sentRetryMsg  struct{}
)

var (
	sentUnread  = text.Const("could not read the sent comments: ")
	sentUnsaved = text.Const("could not keep the sent comments: ")
)

func (m *model) loadSent() tea.Cmd {
	return m.call(func(ctx context.Context) tea.Msg {
		r, err := m.sent.store.Load(ctx)
		return sentLoadedMsg{r, err}
	})
}

func (m *model) nextSent() tea.Cmd {
	return m.call(func(ctx context.Context) tea.Msg {
		r, err := m.sent.store.Next(ctx)
		return sentLoadedMsg{r, err}
	})
}

func (m *model) onLoadedSent(msg sentLoadedMsg) tea.Cmd {
	took := m.takeRecords(msg.result)
	m.sent.loaded = m.sent.loaded || msg.err == nil
	return tea.Batch(took, m.tellSent(msg.err, sentUnread), m.saveSent(), m.nextSent())
}

// takeRecords is takeComments for those that were sent.
func (m *model) takeRecords(r comment.Result) tea.Cmd {
	was := map[string]int{}
	for _, i := range m.sent.set.List(nil) {
		was[i.ID] = len(i.Sent.Replies)
	}
	m.takeInto(m.sent.set, func() { m.sent.set.Take(r) })
	told := m.tellReplies(was)
	if r.Bad == "" {
		return told
	}
	m.log.Warn("the comments that were sent could not be read and were set aside", logging.KeyFile, r.Bad)
	return m.say(text.Concat(text.Const("the sent comments could not be read: kept as "), text.Name(r.Bad)))
}

// tellReplies tells of the replies that came in since the comments had as many as
// in was, and of those that kept a comment from being dismissed. What was there
// when a comment was first read is no news.
func (m *model) tellReplies(was map[string]int) tea.Cmd {
	var got []comment.Item
	var ids, back []string
	n := 0
	for _, i := range m.sent.set.List(m.list.Paths()) {
		has := len(i.Sent.Replies)
		if seen, ok := m.sent.dismissed[i.ID]; ok {
			delete(m.sent.dismissed, i.ID)
			if has > seen {
				m.sent.unnoticed.add(i.ID)
				back = append(back, i.ID)
			}
			continue
		}
		had, ok := was[i.ID]
		if has > had && (ok || m.sent.loaded) {
			m.sent.unnoticed.add(i.ID)
		}
		if ok && has > had {
			got, ids = append(got, i), append(ids, i.ID)
			n += has - had
		}
	}
	if n+len(back) > 0 {
		m.log.Info("replies came in", logging.KeyReplies, n, logging.KeyKept, len(back))
	}
	switch {
	case len(back) > 0:
		return m.tellKept(back)
	case n == 0 || !m.mayTell():
		return nil
	}
	words, them := text.Concat(text.Int(n), text.Const(" replies arrived")), text.Const(" lists them")
	if n == 1 {
		words, them = text.Concat(text.Const("reply to "), where(got[0].Place.Path, got[0].Place.Range)), text.Const(" lists it")
	}
	key := m.settings.Keys.Hint(keymap.Comments, keymap.InDiff)
	if _, listed := m.over.(*commentsPopup); !listed && key != "" && slices.ContainsFunc(got, func(i comment.Item) bool { return !m.below(i) }) {
		words = text.Concat(words, text.Const(" · "), text.Clean(key).Line(), them)
	}
	m.sent.news = words
	return m.sayOf(words, ids, false)
}

// mayTell reports whether a reply can be told of in the last row: not where one
// writes or is asked something, nor in the place of what else is said there.
func (m *model) mayTell() bool {
	return !m.writing() && m.bar == nil && m.typesInto() == nil && m.asking == question{} && !m.diff.AsksDelete() && !m.out.busy() && !m.opening &&
		(!m.message.shown() || m.message.news || m.message.text == m.sent.news)
}

// below reports whether a comment that was sent is below its line in the file on
// the screen.
func (m *model) below(i comment.Item) bool {
	return m.settings.Diff.SentComments && i.Place.Path == m.shown.Path && m.elsewhere(i) == (text.Line{})
}

// addRecords keeps what a send could not write, to be saved from here.
func (m *model) addRecords(cs []comment.Comment) {
	m.takeInto(m.sent.set, func() {
		for _, c := range cs {
			m.sent.set.Add(c)
		}
	})
}

// saveSent is saveComments for those that were sent.
func (m *model) saveSent() tea.Cmd {
	if m.sent.saving {
		return nil
	}
	c, ok := m.sent.set.Unsaved()
	if !ok {
		return nil
	}
	m.sent.saving = true
	return m.call(func(ctx context.Context) tea.Msg {
		r, err := m.sent.store.Save(ctx, c)
		return sentSavedMsg{r, err}
	})
}

func (m *model) onSavedSent(msg sentSavedMsg) tea.Cmd {
	m.sent.saving = false
	took := m.takeRecords(msg.result)
	if msg.err == nil {
		m.sent.told = ""
		return tea.Batch(took, m.saveSent())
	}
	cmds := []tea.Cmd{took, m.tellSent(msg.err, sentUnsaved)}
	if !m.sent.retrying {
		m.sent.retrying = true
		cmds = append(cmds, tea.Tick(saveRetry, func(time.Time) tea.Msg { return sentRetryMsg{} }))
	}
	return tea.Batch(cmds...)
}

// tellSent is tell for those that were sent.
func (m *model) tellSent(err error, what text.Line) tea.Cmd {
	if err == nil {
		return nil
	}
	m.log.Warn("the file of the comments that were sent", logging.KeyError, err)
	if m.sent.told == err.Error() {
		return nil
	}
	m.sent.told = err.Error()
	return m.say(text.Concat(what, text.Clean(err.Error()).Line()))
}

// everyItem is all comments, those that were sent included, to be followed.
func (m *model) everyItem() []comment.Item {
	return append(m.set.List(nil), m.sent.set.List(nil)...)
}

// none reports whether there is no comment to follow.
func (m *model) none() bool { return m.set.Len() == 0 && m.sent.set.Len() == 0 }

// itemOf is a comment, whether or not it was sent.
func (m *model) itemOf(id string) (comment.Item, bool) {
	if i, ok := m.set.Get(id); ok {
		return i, true
	}
	return m.sent.set.Get(id)
}

// move puts all comments where they were followed to. moved is what to tell of,
// which is nothing of those that were sent, but for Again. strayed tells that any
// is elsewhere now.
func (m *model) move(p comment.Places) (moved comment.Moved, strayed bool) {
	moved = m.set.Move(p)
	sent := m.sent.set.Move(p)
	moved.Again = moved.Again || sent.Again
	return moved, len(moved.Files)+len(sent.Files) > 0
}

// sentItems are the comments that were sent. One that is unsent all the same, as
// it could not be taken out of the file, is only among those.
func (m *model) sentItems() []comment.Item {
	return slices.DeleteFunc(m.sent.set.List(m.list.Paths()), func(i comment.Item) bool { return m.set.Unsent(i.Comment) })
}

// sentBoxes are the comments of the file on the screen that were sent, for the
// pane.
func (m *model) sentBoxes() []diffpane.Comment {
	m.sent.page = nil
	if !m.settings.Diff.SentComments {
		return nil
	}
	m.sent.page = m.sent.set.Page(m.seen(), commented(m.shown), m.lines.Rows)
	var out []diffpane.Comment
	for _, b := range m.sent.page.Boxes {
		if m.lost[b.ID] || m.set.Unsent(b.Comment) {
			continue
		}
		s := &diffpane.Sent{At: sentAt(b.Sent.At), First: firstLine(b.Text)}
		s.Change, s.Weight = m.changeOf(b.Item)
		for _, r := range b.Sent.Replies {
			s.Replies = append(s.Replies, diffpane.Reply{At: sentAt(r.At), Text: r.Text})
		}
		if b.Place.Change == comment.Rewritten {
			s.Was = quoteLines(b.Code)
		}
		out = append(out, diffpane.Comment{ID: b.ID, From: b.From, To: b.To, Where: where(m.shown.Path, b.Place.Range), Text: b.Text, Sent: s})
	}
	return out
}

// sentBox is a comment that was sent and is on the screen.
func (m *model) sentBox(id string) (comment.Box, bool) {
	if m.sent.page == nil || !m.current() {
		return comment.Box{}, false
	}
	i := slices.IndexFunc(m.sent.page.Boxes, func(b comment.Box) bool { return b.ID == id })
	if i < 0 {
		return comment.Box{}, false
	}
	return m.sent.page.Boxes[i], true
}

// changeOf is what became of the lines of a comment since it was sent, in words.
// They tell of the lines and not of the comment: whether that is dealt with is
// for the user to see.
func (m *model) changeOf(i comment.Item) (text.Line, diffpane.Weight) {
	if m.looking.unseen[i.ID] || m.lost[i.ID] {
		return text.Line{}, diffpane.Faint
	}
	switch i.Place.Change {
	case comment.Rewritten:
		return text.Const("lines changed"), diffpane.Strong
	case comment.Nearby:
		return text.Const("changed nearby"), diffpane.Noted
	case comment.Elsewhere:
		return text.Const("file changed"), diffpane.Faint
	case comment.Unchanged:
		return text.Const("no change"), diffpane.Faint
	}
	return text.Line{}, diffpane.Faint
}

// quotedLines is how many lines are shown as they were.
const quotedLines = 5

// quoteLines is the lines a comment was on, each after a >, without the blanks that
// all of them begin with.
func quoteLines(c *comment.Code) string {
	var lines []string
	for _, r := range c.Rows {
		if r.New != 0 {
			lines = append(lines, r.Text)
		}
	}
	more := len(lines) - quotedLines
	lines = lines[:min(len(lines), quotedLines)]
	blanks := ""
	for n, l := range slices.DeleteFunc(slices.Clone(lines), func(l string) bool { return strings.TrimSpace(l) == "" }) {
		lead := l[:len(l)-len(strings.TrimLeft(l, " \t"))]
		if n == 0 {
			blanks = lead
		}
		for !strings.HasPrefix(lead, blanks) {
			blanks = blanks[:len(blanks)-1]
		}
	}
	var out strings.Builder
	for _, l := range lines {
		out.WriteString(strings.TrimRight("> "+strings.TrimPrefix(l, blanks), " \t") + "\n")
	}
	if more > 0 {
		out.WriteString("> " + plural(more, text.Const(" more line"), text.Const(" more lines")).String() + "\n")
	}
	return out.String()
}

// sentAt is when a comment was sent, with the day when that is not today.
func sentAt(t time.Time) text.Line {
	t = t.Local()
	if y, d := time.Now().Year(), time.Now().YearDay(); t.Year() != y || t.YearDay() != d {
		return text.Clean(t.Format("Jan 2 15:04")).Line()
	}
	return clock(t)
}

// dismiss forgets comments that were sent, but for those with a reply that the
// user did not notice.
func (m *model) dismiss(ids ...string) tea.Cmd {
	m.unask()
	n := 0
	var kept []string
	for _, id := range ids {
		i, there := m.sent.set.Get(id)
		if there && m.sent.unnoticed.has(id) {
			kept = append(kept, id)
			continue
		}
		if m.sent.set.Delete(id) {
			if m.sent.dismissed == nil {
				m.sent.dismissed = map[string]int{}
			}
			m.sent.dismissed[id] = len(i.Sent.Replies)
			n++
		}
	}
	if n > 0 {
		m.showComments()
	}
	switch {
	case len(kept) > 0:
		return tea.Batch(m.tellKept(kept), m.saveSent())
	case n == 0:
		return nil
	}
	said := text.Const("dismissed the comment")
	if n > 1 {
		said = text.Concat(text.Const("dismissed "), m.count(n))
	}
	return tea.Batch(m.say(said), m.saveSent())
}

// toSentLine puts the cursor on the line of a comment that was sent, for when
// its box is not shown, and reports whether it could.
func (m *model) toSentLine(id string) bool {
	i, ok := m.sent.set.Get(id)
	return ok && !i.Place.New.None() && m.diff.ToLine(i.Place.New.Start)
}
