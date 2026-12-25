package comment

import (
	"fmt"
	"log/slog"
)

// What people wrote and their code are not to be in a log. LogValue keeps them
// out where a value is logged itself. Within a slice or another struct it is
// not asked, so what those are made of also has String, for what prints them,
// and MarshalText, for JSON.

func (c Comment) String() string { return "comment " + c.ID }

// MarshalText leaves the text out.
func (c Comment) MarshalText() ([]byte, error) { return []byte(c.String()), nil }

// LogValue leaves the text out.
func (c Comment) LogValue() slog.Value { return slog.StringValue(c.String()) }

func (r Reply) String() string { return "a reply" }

// MarshalText leaves the text out.
func (r Reply) MarshalText() ([]byte, error) { return []byte(r.String()), nil }

// LogValue leaves the text out.
func (r Reply) LogValue() slog.Value { return slog.StringValue(r.String()) }

func (d Draft) String() string {
	if d.ID == "" {
		return "a new comment"
	}
	return "comment " + d.ID
}

// MarshalText leaves the text out.
func (d Draft) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

// LogValue leaves the text out.
func (d Draft) LogValue() slog.Value { return slog.StringValue(d.String()) }

func (c Code) String() string {
	r := c.Range()
	return fmt.Sprintf("%q new %d-%d old %d-%d", c.Path, r.New.Start, r.New.End, r.Old.Start, r.Old.End)
}

// MarshalText leaves the code out.
func (c Code) MarshalText() ([]byte, error) { return []byte(c.String()), nil }

// LogValue leaves the code out.
func (c Code) LogValue() slog.Value { return slog.StringValue(c.String()) }

func (l CodeLine) String() string { return "a line of code" }

// MarshalText leaves the code out.
func (l CodeLine) MarshalText() ([]byte, error) { return []byte(l.String()), nil }

// LogValue leaves the code out.
func (l CodeLine) LogValue() slog.Value { return slog.StringValue(l.String()) }

func (v Version) String() string {
	switch {
	case !v.There:
		return "none"
	case v.Unread:
		return "not read"
	}
	return fmt.Sprintf("%d bytes", len(v.Text))
}

// MarshalText leaves the text out.
func (v Version) MarshalText() ([]byte, error) { return []byte(v.String()), nil }

// LogValue leaves the text out.
func (v Version) LogValue() slog.Value { return slog.StringValue(v.String()) }

func counted(n int) slog.Value { return slog.StringValue(fmt.Sprintf("%d comments", n)) }

func (r Result) String() string { return r.LogValue().String() }

// MarshalText leaves the text out.
func (r Result) MarshalText() ([]byte, error) { return []byte(r.String()), nil }

// LogValue is how many comments there are.
func (r Result) LogValue() slog.Value { return counted(len(r.comments)) }

// LogValue is how many comments there are.
func (c Changes) LogValue() slog.Value { return counted(len(c.byID)) }

// LogValue is how many comments there are.
func (p Places) LogValue() slog.Value { return counted(len(p.byID)) }

// LogValue is how many comments there are.
func (s *Set) LogValue() slog.Value { return counted(len(s.items)) }

// LogValue is how many comments there are.
func (p *Page) LogValue() slog.Value { return counted(len(p.Boxes)) }

// LogValue is the path of the file.
func (s *Store) LogValue() slog.Value { return slog.StringValue(s.path()) }
