package draw

import (
	"time"

	"github.com/babarot/rexiew/internal/text"
)

// Age is how long ago something was, in as few characters as can be.
func Age(t, now time.Time) text.Line {
	d := now.Sub(t)
	const day = 24 * time.Hour
	switch {
	case d < time.Minute:
		return text.Const("now")
	case d < time.Hour:
		return text.Concat(text.Int(int(d/time.Minute)), text.Const("m"))
	case d < day:
		return text.Concat(text.Int(int(d/time.Hour)), text.Const("h"))
	case d < 7*day:
		return text.Concat(text.Int(int(d/day)), text.Const("d"))
	case d < 365*day:
		return text.Concat(text.Int(int(d/(7*day))), text.Const("w"))
	}
	return text.Concat(text.Int(int(d/(365*day))), text.Const("y"))
}
