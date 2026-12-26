package forge

import (
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"
)

var (
	errNet = errors.New("no network")
	errGit = errors.New("git died")
)

func placeOf(branch, commit string) Place { return Place{Forge: GitHub, name: branch, commit: commit} }

func step(t *testing.T, what string, got, want Step) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: got %+v, want %+v", what, got, want)
	}
}

func status(t *testing.T, f *Follower, want Status) {
	t.Helper()
	if got := f.Status(); got != want {
		t.Fatalf("the status is %+v, want %+v", got, want)
	}
}

// followed is a Follower that has read the pull request of feat at 0.
func followed(t *testing.T) (*Follower, *PR) {
	t.Helper()
	f, pr, at := &Follower{}, &PR{Number: 7}, placeOf("feat", "a")
	status(t, f, Status{Loading: true})
	step(t, "the start", f.Refs(), Step{Place: 1})
	step(t, "the place", f.Placed(date(0), 1, at, nil), Step{Read: 2, At: at})
	status(t, f, Status{Loading: true})
	step(t, "the pull request", f.Got(date(0), 2, pr, nil), Step{})
	status(t, f, Status{PR: pr})
	return f, pr
}

func TestFollowerReadsAgainWhenSomethingChanged(t *testing.T) {
	f, pr := followed(t)
	step(t, "a ref changed", f.Refs(), Step{Place: 3})
	step(t, "the same place", f.Placed(date(0), 3, placeOf("feat", "a"), nil), Step{})
	step(t, "a ref changed", f.Refs(), Step{Place: 4})
	step(t, "a commit", f.Placed(date(0), 4, placeOf("feat", "b"), nil), Step{Read: 5, At: placeOf("feat", "b")})
	status(t, f, Status{PR: pr}) // it stays while it is read

	// One more while that runs: it may have come too late for it.
	step(t, "a ref changed", f.Refs(), Step{Place: 6})
	step(t, "a push", f.Placed(date(0), 6, placeOf("feat", "c"), nil), Step{})
	step(t, "the answer", f.Got(date(0), 5, pr, nil), Step{Read: 7, At: placeOf("feat", "c")})
}

func TestFollowerDropsThePRofAnotherBranch(t *testing.T) {
	f, _ := followed(t)
	f.Refs()
	step(t, "another branch", f.Placed(date(0), 3, placeOf("fix", "a"), nil), Step{Read: 4, At: placeOf("fix", "a")})
	status(t, f, Status{Loading: true})
	f.Refs()
	step(t, "one more while it is read", f.Placed(date(0), 5, placeOf("other", "a"), nil), Step{Stop: true, Read: 6, At: placeOf("other", "a")})
	step(t, "the answer about the one before", f.Got(date(0), 4, &PR{Number: 8}, nil), Step{})
	status(t, f, Status{Loading: true})
	step(t, "no pull request", f.Got(date(0), 6, nil, ErrNoPR), Step{})
	status(t, f, Status{Err: ErrNoPR})

	f.Refs()
	step(t, "the remote is gone", f.Placed(date(0), 7, Place{}, ErrNoForge), Step{})
	status(t, f, Status{Err: ErrNoForge})
	f.Refs()
	step(t, "it is back", f.Placed(date(0), 8, placeOf("other", "a"), nil), Step{Read: 9, At: placeOf("other", "a")})
}

func TestFollowerKeepsThePRWhenItCannotBeRead(t *testing.T) {
	f, pr := followed(t)
	f.Refresh()
	f.Placed(date(0), 3, placeOf("feat", "a"), nil)
	f.Got(date(0), 4, nil, errNet)
	status(t, f, Status{PR: pr, Err: errNet})
	// A rebase leaves the branch for a while.
	f.Refs()
	step(t, "no branch", f.Placed(date(0), 5, Place{}, ErrNoBranch), Step{})
	status(t, f, Status{PR: pr, Err: ErrNoBranch})
	f.Refs()
	step(t, "back on it", f.Placed(date(0), 6, placeOf("feat", "a"), nil), Step{})
	status(t, f, Status{PR: pr, Err: errNet})
	f.Refs()
	step(t, "git failed", f.Placed(date(0), 7, Place{}, errGit), Step{})
	status(t, f, Status{PR: pr, Err: errGit})

	// It is tried again as often as when all is well.
	f.Refs()
	step(t, "soon after the failure", f.Placed(date(0).Add(59*time.Second), 8, placeOf("feat", "a"), nil), Step{})
	f.Refs()
	step(t, "a minute after it", f.Placed(date(0).Add(time.Minute), 9, placeOf("feat", "a"), nil), Step{Read: 10, At: placeOf("feat", "a")})
	f.Got(date(0), 10, nil, ErrNoPR)
	status(t, f, Status{Err: ErrNoPR})
	f.Refs()
	step(t, "soon after there was none", f.Placed(date(0), 11, placeOf("feat", "a"), nil), Step{})
	f.Refs()
	step(t, "a push", f.Placed(date(0), 12, placeOf("feat", "b"), nil), Step{Read: 13, At: placeOf("feat", "b")})
}

// TestFollowerWithoutABranch is for a HEAD that stays detached.
func TestFollowerWithoutABranch(t *testing.T) {
	f, pr := followed(t)
	s, _ := f.Tick(date(1), true)
	step(t, "a tick", s, Step{Place: 3})
	step(t, "no branch", f.Placed(date(1), 3, Place{}, ErrNoBranch), Step{})
	status(t, f, Status{PR: pr, Err: ErrNoBranch})
	s, next := f.Tick(date(1), true)
	step(t, "a tick right after it", s, Step{})
	if want := date(1).Add(time.Minute); !next.Equal(want) {
		t.Errorf("the next is at %v, want %v", next, want)
	}
}

func TestFollowerRefresh(t *testing.T) {
	f, _ := followed(t)
	step(t, "a refresh", f.Refresh(), Step{Place: 3})
	step(t, "the same place", f.Placed(date(0), 3, placeOf("feat", "a"), nil), Step{Read: 4, At: placeOf("feat", "a")})
	step(t, "a refresh while it is read", f.Refresh(), Step{Place: 5})
	step(t, "the same place", f.Placed(date(0), 5, placeOf("feat", "a"), nil), Step{Stop: true, Read: 6, At: placeOf("feat", "a")})
	step(t, "the answer to the first", f.Got(date(0), 4, nil, errNet), Step{})
	f.Got(date(0), 6, nil, nil)
	// One that comes while git looks for the place is not lost.
	step(t, "a ref changed", f.Refs(), Step{Place: 7})
	step(t, "a refresh", f.Refresh(), Step{})
	step(t, "the place", f.Placed(date(0), 7, placeOf("feat", "a"), nil), Step{Read: 8, At: placeOf("feat", "a"), Place: 9})
	step(t, "the place again", f.Placed(date(0), 9, placeOf("feat", "a"), nil), Step{})
}

// TestFollowerPace has refs change all the time, as with a fetch that runs in
// the background, on a clock of its own. The pull request is still read every
// minute, and no more often when there is none.
func TestFollowerPace(t *testing.T) {
	type event struct {
		at time.Time
		do func(now time.Time) Step
	}
	for seed := range int64(300) {
		r := rand.New(rand.NewSource(seed))
		// Up to so long from one change to the next, and for one answer.
		pause, slow := []int{500, 5000, 40000}[r.Intn(3)], []int{100, 3000}[r.Intn(2)]
		answer := []error{nil, ErrNoPR, errNet}[r.Intn(3)]
		wait := func(most int) time.Duration { return time.Duration(1+r.Intn(most)) * time.Millisecond }
		f, at := &Follower{}, placeOf("feat", "a")
		events := []event{{date(0), nil}}
		var tick, began, ended time.Time
		reads := 0
		for now := date(0); now.Before(date(0).Add(15 * time.Minute)); {
			i := 0
			for j := range events {
				if events[j].at.Before(events[i].at) {
					i = j
				}
			}
			var todo []Step
			if e := events[i]; !tick.IsZero() && tick.Before(e.at) {
				now = tick
			} else {
				now = e.at
				events = append(events[:i:i], events[i+1:]...)
				if e.do == nil { // a ref changed
					todo = append(todo, f.Refs())
					events = append(events, event{now.Add(wait(pause)), nil})
				} else {
					todo = append(todo, e.do(now))
				}
			}
			var s Step
			s, tick = f.Tick(now, true)
			for _, s := range append(todo, s) {
				if s.Place != 0 {
					events = append(events, event{now.Add(wait(slow)), func(now time.Time) Step { return f.Placed(now, s.Place, at, nil) }})
				}
				if s.Read == 0 {
					continue
				}
				if !ended.IsZero() && now.Before(ended.Add(interval)) {
					t.Fatalf("seed %d: read again %s after the last", seed, now.Sub(ended))
				}
				began = now
				reads++
				events = append(events, event{now.Add(wait(slow)), func(now time.Time) Step {
					ended = now
					if answer != nil {
						return f.Got(now, s.Read, nil, answer)
					}
					return f.Got(now, s.Read, &PR{}, nil)
				}})
			}
			if late := now.Sub(began); !began.IsZero() && late > interval+20*time.Second {
				t.Fatalf("seed %d: not read for %s, with a change every %d ms", seed, late, pause)
			}
		}
		if reads < 10 {
			t.Fatalf("seed %d: read %d times in 15 minutes", seed, reads)
		}
	}
}

func TestFollowerTick(t *testing.T) {
	f, pr := followed(t)
	tick := func(what string, after time.Duration, open bool, want Step, next time.Duration) {
		t.Helper()
		s, at := f.Tick(date(0).Add(after), open)
		step(t, what, s, want)
		if next == 0 && !at.IsZero() || next != 0 && !at.Equal(date(0).Add(next)) {
			t.Fatalf("%s: the next is at %v, want %v after the start", what, at, next)
		}
	}
	tick("before a minute", 59*time.Second, true, Step{}, time.Minute)
	tick("not on the screen", time.Hour, false, Step{}, 0)
	tick("a minute", time.Minute, true, Step{Place: 3}, 0)
	tick("while git looks", 2*time.Minute, true, Step{}, 0)
	step(t, "the same place", f.Placed(date(0), 3, placeOf("feat", "a"), nil), Step{Read: 4, At: placeOf("feat", "a")})
	tick("while it is read", 3*time.Minute, true, Step{}, 0)
	f.Got(date(0).Add(3*time.Minute), 4, pr, nil)
	tick("after it", 3*time.Minute, true, Step{}, 4*time.Minute)
}

func told(log []any) string {
	var b strings.Builder
	for _, v := range log {
		fmt.Fprintf(&b, "%T %+v\n", v, v)
	}
	return b.String()
}

// TestFollowerRandom has things happen in any order. No pull request may show
// for another branch, and when all is quiet it is that of the branch as it is.
func TestFollowerRandom(t *testing.T) {
	type job struct {
		id   int
		read bool
		at   Place
		seen Place // where it was when the answer was made
		made bool
	}
	for seed := range int64(800) {
		r := rand.New(rand.NewSource(seed))
		f, now, at := &Follower{}, date(0), placeOf("feat", "0")
		var jobs []job
		var log []any // written out only when it fails
		do := func(s Step) {
			log = append(log, s)
			if s.Place != 0 {
				jobs = append(jobs, job{id: s.Place})
			}
			if s.Read != 0 {
				jobs = append(jobs, job{id: s.Read, read: true, at: s.At})
			}
		}
		prs := map[*PR]Place{}
		work := func(quiet bool) {
			i := r.Intn(len(jobs))
			j := &jobs[i]
			if !j.made {
				j.seen, j.made = at, true
				return
			}
			done := *j
			jobs = append(jobs[:i:i], jobs[i+1:]...)
			var err error
			if !quiet && r.Intn(5) == 0 {
				err = []error{errNet, ErrNoBranch}[r.Intn(2)]
			}
			log = append(log, done, err)
			if !done.read {
				do(f.Placed(now, done.id, done.seen, err))
				return
			}
			if err != nil {
				do(f.Got(now, done.id, nil, errNet))
				return
			}
			pr := &PR{}
			prs[pr] = done.at
			do(f.Got(now, done.id, pr, nil))
		}
		do(f.Refs())
		for n := range 60 {
			now = now.Add(time.Duration(r.Intn(40)) * time.Second)
			switch k := r.Intn(10); {
			case k == 0:
				at = placeOf([]string{"feat", "fix"}[r.Intn(2)], fmt.Sprint(n))
				log = append(log, at)
				do(f.Refs())
			case k == 1:
				at.commit = fmt.Sprint(n)
				log = append(log, at)
				do(f.Refs())
			case k == 2:
				do(f.Refresh())
			case k < 5:
				s, _ := f.Tick(now, true)
				do(s)
			case len(jobs) > 0:
				work(false)
			}
			if pr := f.Status().PR; pr != nil && !prs[pr].SameBranch(f.at) {
				t.Fatalf("seed %d: the pull request is of %+v, and the place is %+v\n%s", seed, prs[pr], f.at, told(log))
			}
		}
		now = now.Add(time.Hour)
		s, _ := f.Tick(now, true)
		do(s)
		for len(jobs) > 0 {
			work(true)
		}
		// A failure at the end is made up for a minute later.
		s, _ = f.Tick(now.Add(time.Hour), true)
		for do(s); len(jobs) > 0; {
			work(true)
		}
		if got := f.Status(); got.PR == nil || got.Err != nil || prs[got.PR] != at {
			t.Fatalf("seed %d: ended with %+v of %+v, and the place is %+v\n%s", seed, got, prs[got.PR], at, told(log))
		}
	}
}

// TestFollowerSoon reads more often for a while after a change of the branch, and
// only as long as it has no pull request.
func TestFollowerSoon(t *testing.T) {
	f, pr := followed(t)
	next := func(what string, now, want time.Duration) {
		t.Helper()
		s, at := f.Tick(date(0).Add(now), true)
		step(t, what, s, Step{})
		if !at.Equal(date(0).Add(want)) {
			t.Fatalf("%s: the next is at %v, want %v after the start", what, at, want)
		}
	}
	job := 2
	reads := func(now time.Duration, at Place, pr *PR, err error) {
		t.Helper()
		f.Refresh()
		step(t, "the place", f.Placed(date(0).Add(now), job+1, at, nil), Step{Read: job + 2, At: at})
		f.Got(date(0).Add(now), job+2, pr, err)
		job += 2
	}
	none := &NoPRError{}
	reads(0, placeOf("feat", "a"), nil, none)
	next("with no change since the start", 0, time.Minute)
	reads(time.Minute, placeOf("feat", "b"), nil, none)
	next("after a change", time.Minute, 70*time.Second)
	reads(2*time.Minute, placeOf("feat", "b"), nil, errNet)
	next("when it cannot be read", 2*time.Minute, 3*time.Minute)
	reads(179*time.Second, placeOf("feat", "b"), nil, none)
	next("the last soon after it", 179*time.Second, 189*time.Second)
	reads(3*time.Minute, placeOf("feat", "b"), nil, none)
	next("a while after it", 3*time.Minute, 4*time.Minute)
	reads(5*time.Minute, placeOf("fix", "b"), nil, none)
	next("on another branch", 5*time.Minute, 310*time.Second)
	reads(6*time.Minute, placeOf("fix", "b"), pr, nil)
	next("with a pull request", 6*time.Minute, 7*time.Minute)
}
