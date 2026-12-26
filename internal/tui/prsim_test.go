package tui

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/text"
)

// pull has the pull request change, fail, go away or come back.
func (s *simulation) pull() string {
	s.pulls++
	switch s.rnd.IntN(9) {
	case 0:
		s.hub.set(false, func() { s.hub.err = errors.New("no network") })
		return "the pull request cannot be read"
	case 1:
		s.hub.set(true, func() { s.hub.placeErr = forge.ErrNoBranch })
		return "a rebase begins"
	case 2:
		s.hub.set(true, func() { s.hub.err = forge.ErrNoPR })
		return "there is no pull request"
	}
	pr := s.newPull()
	s.hub.set(true, func() {
		s.hub.pr, s.hub.err, s.hub.placeErr = pr, nil, nil
		s.hub.at = forge.Place{Forge: forge.GitHub, Branch: text.Clean([]string{"feat", "feat", "feat", "fix"}[s.rnd.IntN(4)]).Line()}
	})
	return fmt.Sprintf("a pull request with %d threads", len(pr.Threads))
}

// quote begins a comment from a thread that is on a line. Half of the time the
// next step comes while the line is looked for.
func (s *simulation) quote() {
	s.t.Helper()
	s.keys("esc", "esc", "3")
	for range 8 {
		if i, ok := s.m.pr.pane.Chosen(); !ok || i.Thread != nil && i.Thread.OnLine() {
			break
		}
		s.keys("n")
	}
	s.take(keyPress("c"))
	// An enter among keys held before would save it, and what comes then is for the
	// program again.
	if s.m.trip.typed && len(s.m.held) == 0 && s.rnd.IntN(2) == 0 {
		s.typesEarly()
	}
	if s.rnd.IntN(2) == 0 {
		s.pass(time.Second)
		s.pass(time.Second)
		if s.m.writing() {
			s.keys("y", "enter")
		}
	}
}

// typesEarly types letters that are commands elsewhere before the comment is open.
// They are to be in it, or nowhere.
func (s *simulation) typesEarly() {
	s.t.Helper()
	const typed = "qddsS12yQ"
	m := s.m
	if m.out.busy() || m.out.copying || m.out.leaving { // which can end meanwhile
		return
	}
	quit, comments, sent, copied := s.quit, m.set.List(nil), len(s.rex.got()), len(s.copied)
	for _, k := range typed {
		s.take(keyPress(string(k)))
	}
	for range 100 {
		if !m.trip.typed {
			break
		}
		s.pass(200 * time.Millisecond)
	}
	d, open := m.diff.Writing()
	gone := slices.DeleteFunc(comments, func(i comment.Item) bool {
		_, there := m.set.Get(i.ID)
		return there || s.deleted[i.ID] // by another rexiew
	})
	switch {
	case m.trip.typed:
		s.t.Fatalf("the comment is waited for without an end: %+v", m.trip)
	case open && !strings.HasSuffix(d.Text, typed), len(m.held) > 0, s.quit != quit, len(s.copied) != copied,
		len(gone) > 0, len(s.rex.got()) != sent, !open && m.over != nil:
		s.t.Fatalf("what was typed for a comment was done: open %v, %q, held %v, quit %v, %d comments gone, %d copied, %d sent, over %T", open, d.Text, m.held, s.quit, len(gone), len(s.copied)-copied, len(s.rex.got())-sent, m.over)
	}
}

// newPull is one whose last commit has the files as they are now. Each thread
// says the text of its last line, for rightQuotes.
func (s *simulation) newPull() *forge.PR {
	commit := fmt.Sprintf("%040d", s.pulls)
	files := map[string]string{}
	for _, p := range s.paths {
		if now, ok := s.files[p]; !ok {
			files[p] = simOld
		} else if now != "" {
			files[p] = now
		}
	}
	pr := shopPR()
	pr.Title, pr.HeadCommit, pr.HeadHere = text.Clean(fmt.Sprint("state ", s.pulls)).Line(), commit, s.rnd.IntN(6) > 0
	pr.Threads = nil
	pr.Info = s.newInfo(pr.Info)
	if s.rnd.IntN(5) == 0 {
		pr.Unread = []forge.Part{forge.PartInfo}
	}
	pr.Body = messageOf("Read [this](https://example.com/plan) first, not [that](https://github.com@evil.example/).\n\n" + pr.Body.Text.String())
	for n := range s.rnd.IntN(6) {
		path := s.paths[s.rnd.IntN(len(s.paths))]
		lines := strings.Split(strings.TrimSuffix(files[path], "\n"), "\n")
		at := 1 + s.rnd.IntN(len(lines))
		c := saidBy("ren", n, "on "+lines[at-1]+"\n\nmore", fmt.Sprintf("#%d", s.rnd.IntN(12)))
		pr.Threads = append(pr.Threads, forge.Thread{Path: forge.ParsePath(path), Start: max(at-s.rnd.IntN(3), 1), Line: at,
			Resolved: s.rnd.IntN(4) == 0, Outdated: s.rnd.IntN(6) == 0, Removed: s.rnd.IntN(8) == 0, Comments: []forge.Comment{c}})
	}
	s.hub.set(false, func() { s.hub.commits[commit] = files })
	return pr
}

// newInfo is some of i, and now and then with names that no pane has room for.
func (s *simulation) newInfo(i forge.Info) forge.Info {
	i.Reviewers, i.Assignees = i.Reviewers[:s.rnd.IntN(len(i.Reviewers)+1)], i.Assignees[:s.rnd.IntN(2)]
	i.Labels, i.Closes = i.Labels[:s.rnd.IntN(len(i.Labels)+1)], i.Closes[:s.rnd.IntN(2)]
	for range s.rnd.IntN(2) * s.rnd.IntN(50) {
		i.Labels = append(i.Labels, forge.Label{Name: text.Clean(strings.Repeat("長い ", s.rnd.IntN(30))).Line()})
	}
	if s.rnd.IntN(3) == 0 {
		i.Milestone = forge.Milestone{}
	}
	if s.rnd.IntN(4) == 0 {
		i.Size = forge.Size{}
	}
	return i
}

// rightQuotes fails when a comment that was just written quotes what was said of
// another line. It goes by what d began with, as the user can write into the
// quote.
func (s *simulation) rightQuotes(d comment.Draft) {
	s.t.Helper()
	for _, i := range s.m.set.List(nil) {
		if i.Quote == "" || s.quotes[i.ID] {
			continue
		}
		s.quotes[i.ID] = true
		if d.Quote != i.Quote || d.ID != "" {
			continue // it was begun and saved by one message
		}
		first, _, _ := strings.Cut(d.Text, "\n")
		said, ok := strings.CutPrefix(first, "> ren: on")
		if !ok {
			s.t.Fatalf("a quote begins with %q", first)
		}
		last := i.Code.Rows[len(i.Code.Rows)-1].Text
		clean, _, _ := strings.Cut(text.Clean(last).String(), "<!--") // which is not shown, and so not quoted
		if strings.TrimSpace(clean) != strings.TrimSpace(said) {
			s.t.Fatalf("what was said of %q is on %q", said, last)
		}
	}
}

// quietPull checks the PR tab once nothing more comes, and leaves it.
func (s *simulation) quietPull() {
	s.t.Helper()
	m := s.m
	s.pulls++ // it is told from the one before by its title
	pr := s.newPull()
	s.hub.set(true, func() {
		s.hub.pr, s.hub.err, s.hub.placeErr = pr, nil, nil
		s.hub.at = forge.Place{Forge: forge.GitHub, Branch: text.Const("feat")}
	})
	s.keys("esc", "esc", "esc", "esc")
	if !m.pr.open {
		s.keys("3")
	}
	for range 300 {
		s.pass(500 * time.Millisecond)
		if st := m.pr.next.Status(); st.PR != nil && st.PR.Title == pr.Title && st.Err == nil && !m.pr.reads.goes() {
			break
		}
	}
	if st := m.pr.next.Status(); !m.pr.open || st.PR == nil || st.PR.Title != pr.Title || st.Err != nil || m.pr.ready == nil || m.pr.ready.PR != st.PR {
		s.t.Fatalf("the pull request is not the last one: open %v, %+v", m.pr.open, st)
	}
	if m.trip.visit != nil || m.trip.typed || m.pr.asked || m.pr.reads.goes() || s.hub.now != 0 || s.hub.most > 1 {
		s.t.Errorf("not over: on the way %+v, asked %v, reading %v, %d at a time", m.trip, m.pr.asked, m.pr.reads.goes(), s.hub.most)
	}
	want := map[string]bool{}
	for _, i := range m.set.List(nil) {
		if i.Quote != "" {
			want[i.Quote] = true
		}
	}
	s.keys("esc")
	w, h := m.width, m.height
	s.send(tea.WindowSizeMsg{Width: 200, Height: 60}) // room for all there is to a row
	if slices.ContainsFunc(pr.Threads, func(t forge.Thread) bool { return want["thread "+t.Comments[0].URL.String()] && !t.Resolved }) {
		m.pr.pane.Body().Down(-10000)
		marked, folded := false, false
		for last := ""; ; {
			rows := plain(m.pr.pane.BodyView().Lines)
			if rows == last {
				break
			}
			last = rows
			marked, folded = marked || regexp.MustCompile(`● (now|\d)`).MatchString(rows), folded || strings.Contains(rows, "▸ Comments")
			m.pr.pane.Body().Page(1)
		}
		if !marked && !folded {
			s.t.Errorf("no mark for a quote:\n%s", s.text())
		}
	}
	s.send(tea.WindowSizeMsg{Width: w, Height: h})
	s.run(m.fromPull(m.tab))
	s.send(nil) // as the key does that closes it: files can have come below it, and are read now
	s.pass(5 * time.Second)
	s.settle()
}
