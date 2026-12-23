package tui

import "context"

// latest is something that is asked for beside the screen, where what is asked
// for next takes the place of what was before: that is ended, and an answer it
// gives anyway is told by its number.
type latest struct {
	n    int
	ctx  context.Context
	drop context.CancelFunc // nil when nothing is asked for
}

// begin is the context and the number of what is asked for now.
func (l *latest) begin(of context.Context) (context.Context, int) {
	l.end()
	l.ctx, l.drop = context.WithCancel(of)
	return l.ctx, l.n
}

func (l *latest) end() {
	l.n++
	if l.drop != nil {
		l.drop()
		l.drop = nil
	}
}

// goes reports that something is asked for, and nobody said that it is over.
func (l *latest) goes() bool { return l.drop != nil }
