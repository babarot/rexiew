package send

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/text"
)

// Sent is one send, to look at and to copy again. It cannot be changed.
type Sent struct {
	// ID is that in comment.Sent.
	ID string
	At time.Time
	// To is the agent as it was called then.
	To       text.Line
	Comments []SentComment
	// Text is what the agent got, but for how to reply: a copy is for another
	// agent, and only the first one can.
	Text text.Prose
}

// SentComment is a comment that was sent, for one row.
type SentComment struct {
	// Where is its place as the agent was told, and First the first line it
	// has.
	Where, First text.Line
}

func newSent(id string, at time.Time, to Agent, items []comment.Item, t text.Prose) Sent {
	s := Sent{ID: id, At: at, To: to.Title(), Text: t}
	for _, i := range items {
		c := SentComment{Where: place(i)}
		if l := said(i.Comment); len(l) > 0 {
			c.First = line(l[0])
		}
		s.Comments = append(s.Comments, c)
	}
	return s
}

// History is what was sent since rexiew started. It is only
// in memory: that text is in the conversation of the agent too, and the comments
// are kept on their own. The zero History is empty.
type History struct{ sent []Sent }

// Add adds the latest send.
func (h *History) Add(s Sent) { h.sent = append(h.sent, s) }

// Len is how many sends there were.
func (h *History) Len() int { return len(h.sent) }

// At is a send, where 0 is the latest.
func (h *History) At(n int) Sent { return h.sent[len(h.sent)-1-n] }

func (s Sent) String() string { return fmt.Sprintf("%d comments", len(s.Comments)) }

// MarshalText leaves the text out.
func (s Sent) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// LogValue leaves the text out.
func (s Sent) LogValue() slog.Value { return slog.StringValue(s.String()) }

func (c SentComment) String() string { return c.Where.String() }

// MarshalText leaves the text out.
func (c SentComment) MarshalText() ([]byte, error) { return []byte(c.String()), nil }

// LogValue leaves the text out.
func (c SentComment) LogValue() slog.Value { return slog.StringValue(c.String()) }

// LogValue is how many sends there were.
func (h *History) LogValue() slog.Value { return slog.StringValue(fmt.Sprintf("%d sends", h.Len())) }
