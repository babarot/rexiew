package forge

import (
	"errors"
	"time"
)

// interval is the time between two readings while the pull request is on the
// screen. What changes on a forge leaves no trace in the repository.
const interval = time.Minute

// Most pull requests are made right after a push, which is read before there is
// one. So a branch without one is read every soonInterval for as long as soon
// after a change of it. That is not for all the time, as the forge allows only so
// many readings, for this and all else that the user runs.
const (
	soonInterval = 10 * time.Second
	soon         = 2 * time.Minute
)

// Step is what the caller has to do after it told the Follower something: all
// of it, as one can ask for several things. The zero value is nothing.
type Step struct {
	// Stop is that the reading under way is of no use any more. It goes before
	// Read, which may ask for the next.
	Stop bool
	// Place, unless zero, asks for a call of Client.Place. The answer goes to
	// Placed with this number.
	Place int
	// Read, unless zero, asks for a call of Client.Read with At. The
	// answer goes to Got with this number.
	Read int
	At   Place
}

// Follower decides when to read the pull request again, and what of the
// answers counts. It has no clock and runs nothing. It is for one goroutine.
type Follower struct {
	jobs int

	placing int  // the number of the Client.Place under way
	again   bool // something changed since it began
	// asked is that the pull request is to be read also when the place is the
	// same, and byUser that it cannot wait for a reading under way.
	asked, byUser bool

	reading int // the number of the Client.Read under way
	queued  bool
	read    time.Time // when the last one ended, or could not begin

	placed bool // at is known
	at     Place
	moved  time.Time // when at last became another one, and zero before that
	pr     *PR
	// readErr is of the last reading, and placeErr of the last look for the
	// place.
	readErr, placeErr error
}

// Status is what is known of the pull request.
type Status struct {
	// PR is the last that was read, and nil when there is none or none could be
	// read yet.
	PR *PR
	// Err is why there is no PR, or why the one that is there may be out of
	// date: ErrNoBranch when it is of the branch that was checked out before.
	Err error
	// Loading is that nothing is known yet and it is being read.
	Loading bool
}

// Status is how it is now.
func (f *Follower) Status() Status {
	s := Status{PR: f.pr, Err: f.readErr}
	if f.placeErr != nil {
		s.Err = f.placeErr
	}
	s.Loading = s.PR == nil && s.Err == nil
	return s
}

// Refs tells that HEAD, a branch, a remote or what was pushed may have
// changed. Tell it once at the start as well.
func (f *Follower) Refs() Step { return f.look() }

// Refresh tells that the user asked to read it again.
func (f *Follower) Refresh() Step {
	f.asked, f.byUser = true, true
	return f.look()
}

// Tick tells the time, and whether the pull request is on the screen. Call it
// when it comes on the screen, at next unless that is zero, and after every
// answer.
func (f *Follower) Tick(now time.Time, open bool) (s Step, next time.Time) {
	if !open || f.reading != 0 {
		return Step{}, time.Time{}
	}
	if !f.due(now) {
		return Step{}, f.next()
	}
	f.asked = true
	if f.placing != 0 {
		return Step{}, time.Time{} // its answer starts the reading
	}
	return f.look(), time.Time{}
}

func (f *Follower) due(now time.Time) bool { return !now.Before(f.next()) }

// next is when to read again.
func (f *Follower) next() time.Time {
	if errors.Is(f.readErr, ErrNoPR) && f.read.Before(f.moved.Add(soon)) {
		return f.read.Add(soonInterval)
	}
	return f.read.Add(interval)
}

func (f *Follower) look() Step {
	if f.placing != 0 {
		f.again = true
		return Step{}
	}
	f.again = false
	f.jobs++
	f.placing = f.jobs
	return Step{Place: f.placing}
}

// Placed answers Step.Place at now.
func (f *Follower) Placed(now time.Time, job int, at Place, err error) Step {
	if job != f.placing || job == 0 {
		return Step{}
	}
	f.placing = 0
	var s Step
	f.placeErr = err
	if err == nil && at != f.at && f.at != (Place{}) { // the first one is no change
		f.moved = now
	}
	switch {
	case errors.Is(err, ErrNoForge):
		s = f.forget()
	case err != nil:
		// The pull request stays. A rebase has no branch for a while, and comes
		// back to it.
	case !f.placed || !at.SameBranch(f.at):
		s = f.forget()
		f.start(&s, at)
	case f.reading != 0 && !f.byUser:
		if at != f.at {
			// The one under way may have been too early to see it.
			f.queued, f.at = true, at
		}
	case f.asked || at != f.at || f.readErr != nil && f.due(now):
		f.start(&s, at)
	}
	f.asked, f.byUser = false, false
	if err != nil && f.reading == 0 && f.due(now) {
		f.read = now // or Tick would ask again at once
	}
	if f.again {
		// This answer may be from before the last change. It counts all the
		// same, since there may be no end of changes.
		s.Place = f.look().Place
	}
	return s
}

// forget drops the pull request, which is of another branch.
func (f *Follower) forget() Step {
	s := Step{Stop: f.reading != 0}
	f.pr, f.readErr, f.placed, f.reading, f.queued = nil, nil, false, 0, false
	return s
}

func (f *Follower) start(s *Step, at Place) {
	s.Stop = s.Stop || f.reading != 0
	f.jobs++
	f.reading, f.queued = f.jobs, false
	f.placed, f.at = true, at
	s.Read, s.At = f.reading, at
}

// Got answers Step.Read at now. Without a pull request the one before stays,
// unless err tells that there is none.
func (f *Follower) Got(now time.Time, job int, pr *PR, err error) Step {
	if job != f.reading || job == 0 {
		return Step{}
	}
	f.reading, f.read = 0, now
	switch {
	case err == nil:
		f.pr, f.readErr = pr, nil
	case errors.Is(err, ErrNoPR), errors.Is(err, ErrNoForge):
		f.pr, f.readErr = nil, err
	default:
		f.readErr = err
	}
	var s Step
	if f.queued {
		f.start(&s, f.at)
	}
	return s
}
