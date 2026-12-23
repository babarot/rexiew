package rex

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
)

// model is what is known of the session: what Rex answered, with the events
// that came since put on top, so that an agent that changes its state all the
// time costs no call of rex.
//
// Every connection to the events starts it anew, since what happened before
// that was missed. An answer is taken in only on the connection it was asked
// on.
type model struct {
	self   string // the block of rexiew
	limits limits

	mu   sync.Mutex
	conn int   // the number of the connection; 0 before the first
	down error // why there is no connection
	// session is the one the events are of, once one told, and drop ends the
	// connection.
	session string
	drop    context.CancelCauseFunc

	viewed bool // panes is of this connection
	stale  bool // panes has to be asked for
	view   try
	panes  []pane
	blocks map[string]*block
	roots  map[string]*root // by folder
	// look is for what the shells run, which is asked for all of them at once,
	// and again from time to time, since no event tells that a program ended.
	look  try
	clock int       // goes up with every event of a block
	heard time.Time // when the first event came since takeHeard
}

// block is what is known of one pane. An answer that was asked for before the
// last event of its kind came is older than the event, and is dropped.
type block struct {
	record    *record // nil for none
	hasRecord bool
	recordAt  int

	procs    processes
	hasProcs bool
	procsAt  int

	// began is when the program began that the shell in the foreground runs,
	// and tty the terminal of that shell. They are asked for only when that
	// shell reported.
	began    time.Time
	hasBegan bool
	tty      string
	looked   bool // an answer was taken once, or it failed

	try try
}

// asksShell tells whether the system has to be asked what the shell in b runs.
func (b *block) asksShell(p pane) bool {
	return p.local && !b.unknown() && b.procs.shellReports(b.record)
}

type root struct {
	path  string
	known bool
	try   try
}

// try is how it goes with asking for one thing. Each has a wait of its own, so
// that what does not answer holds up nothing else.
type try struct {
	busy  bool // being asked for
	asked bool // was asked for, whatever came of it
	due   time.Time
	wait  time.Duration
	// err is the first failure since it last went well. The later ones may be
	// put in other words, and would be told of as something new.
	err error
}

// done notes the end of an ask, after which the next is not before rest.
func (t *try) done(err error, rest time.Duration, l limits) {
	t.busy, t.asked = false, true
	if err == nil {
		t.err, t.wait, t.due = nil, 0, time.Now().Add(rest)
		return
	}
	if t.err == nil {
		t.err = err
	}
	t.wait = min(max(2*t.wait, l.minRetry), l.maxRetry)
	t.due = time.Now().Add(t.wait)
}

// sooner has the next ask wait no longer than is needed to not ask all the
// time.
func (t *try) sooner(l limits) {
	if soon := time.Now().Add(l.spacing); t.due.After(soon) {
		t.due = soon
	}
}

// newModel is a model that events may or may not come to.
func newModel(self string, l limits) *model {
	return &model{self: self, limits: l, stale: true, blocks: map[string]*block{}, roots: map[string]*root{}}
}

// takeHeard is when the first event came since it was last called, or zero.
func (m *model) takeHeard() time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	at := m.heard
	m.heard = time.Time{}
	return at
}

// connect starts the model anew for a new connection, which drop ends.
func (m *model) connect(drop context.CancelCauseFunc) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.conn++
	m.down, m.session, m.drop = nil, "", drop
	m.viewed, m.stale, m.view, m.look, m.panes = false, true, try{}, try{}, nil
	m.blocks, m.roots = map[string]*block{}, map[string]*root{}
}

func (m *model) disconnect(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.down = err
}

func (m *model) connection() (conn int, down error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.conn, m.down
}

// event is one line of rex events.
type event struct {
	Payload struct {
		Session string `json:"session_id"`
		Event   struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		} `json:"event"`
	} `json:"payload"`
}

type blockEvent struct {
	Block   string          `json:"block_id"`
	Name    string          `json:"name"`
	Payload json.RawMessage `json:"payload"`
}

// apply takes in one line of rex events, and tells whether something may be
// different now. The events that a client came or went are among those that
// change nothing: every run of rex makes them, so to ask Rex because of one
// would never end.
func (m *model) apply(src []byte) bool {
	var e event
	if json.Unmarshal(src, &e) != nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.session == "" {
		m.session = e.Payload.Session
	}
	if m.heard.IsZero() {
		m.heard = time.Now()
	}
	in := e.Payload.Event
	switch in.Type {
	case "session_view_changed":
		m.stale = true
		return true
	case "block_closed":
		var b blockEvent
		if json.Unmarshal(in.Payload, &b) != nil {
			return false
		}
		m.gone(b.Block)
		m.stale = true
		return true
	case "block_event":
		var b blockEvent
		return json.Unmarshal(in.Payload, &b) == nil && b.Block != "" && m.applyBlock(b)
	}
	return false
}

func (m *model) applyBlock(e blockEvent) bool {
	b := m.blocks[e.Block]
	if b == nil {
		b = &block{} // new, and in the view soon
	}
	switch e.Name {
	case "program_status_changed":
		var p struct {
			ID     string `json:"id"`
			Record record `json:"record"`
		}
		if json.Unmarshal(e.Payload, &p) != nil || p.ID != "" || p.Record.ID != "" {
			return false
		}
		m.clock++
		b.record, b.hasRecord, b.recordAt = &p.Record, true, m.clock
		if o := p.Record.Owner; o != nil && !o.is(b.procs.Foreground) {
			b.hasProcs = false // it was in the foreground just now
		}
	case "program_status_removed":
		var p struct {
			IDs []string `json:"ids"`
		}
		if json.Unmarshal(e.Payload, &p) != nil || !slices.Contains(p.IDs, "") {
			return false
		}
		m.clock++
		b.record, b.hasRecord, b.recordAt = nil, true, m.clock
	case "process_changed":
		var p processes
		if json.Unmarshal(e.Payload, &p) != nil {
			return false
		}
		if p.Child == nil {
			p.Child = b.procs.Child // the event does not tell it
		}
		m.newProcs(b, p)
	default:
		return false
	}
	// The pane is there after all, so a long wait is not for it.
	b.try.sooner(m.limits)
	// The shell may be another one of the same name now, or run an agent after
	// all.
	if _, agent := b.record.app(); agent && (e.Name == "process_changed" || b.began.IsZero()) {
		m.look.sooner(m.limits)
	}
	m.blocks[e.Block] = b
	return true
}

// newProcs takes in what runs in b now. What was asked about its shell before
// is of what ran there then.
func (m *model) newProcs(b *block, p processes) {
	if !p.Foreground.is(b.procs.Foreground) {
		b.began, b.hasBegan, b.tty = time.Time{}, false, ""
		m.look.sooner(m.limits)
	}
	m.clock++
	b.procs, b.hasProcs, b.procsAt = p, true, m.clock
}

// gone takes a block out that is no longer there.
func (m *model) gone(id string) {
	delete(m.blocks, id)
	m.panes = slices.DeleteFunc(slices.Clone(m.panes), func(p pane) bool { return p.id == id })
}

// unknown tells whether something of b has to be asked for. What runs in a
// block matters only when an agent told of itself there.
func (b *block) unknown() bool {
	if !b.hasRecord {
		return true
	}
	_, agent := b.record.app()
	return agent && !b.hasProcs
}

// job is one thing to ask for: the view, a block, what the shells run, or the
// root of a folder.
type job struct {
	conn       int
	block, dir string // the view when both are empty
	shells     []shell
}

// work gives the jobs that are due, which are then taken to be under way, and
// when the next one is, if any. hold tells that something is asked for the
// first time, without which the agents would only be a part of them.
func (m *model) work() (jobs []job, next time.Time, hold bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	add := func(t *try, j job) {
		switch {
		case t.busy:
		case now.Before(t.due):
			if next.IsZero() || t.due.Before(next) {
				next = t.due
			}
		default:
			t.busy = true
			j.conn = m.conn
			jobs = append(jobs, j)
		}
		hold = hold || t.busy && !t.asked
	}
	if m.stale {
		if add(&m.view, job{}); len(jobs) > 0 {
			m.stale = false // a change from here on makes it so again
		}
	}
	var shells []shell
	first := false // one of them was not asked for yet
	for _, p := range m.panes {
		b := m.blocks[p.id]
		if b == nil {
			b = &block{}
			m.blocks[p.id] = b
		}
		if b.unknown() {
			add(&b.try, job{block: p.id})
		}
		if b.asksShell(p) {
			shells = append(shells, shell{block: p.id, pid: b.procs.Foreground.PID, tty: b.tty})
			first = first || !b.looked
		}
	}
	if first {
		m.look.due = time.Time{}
	}
	if len(shells) > 0 {
		add(&m.look, job{shells: shells})
	}
	hold = hold || first
	agents := m.agents()
	for dir := range m.roots {
		if !slices.ContainsFunc(agents, func(a Agent) bool { return a.Dir == dir }) {
			delete(m.roots, dir)
		}
	}
	for _, a := range agents {
		if a.Dir == "" {
			continue
		}
		r := m.roots[a.Dir]
		if r == nil {
			r = &root{}
			m.roots[a.Dir] = r
		}
		// Known or not: a folder can come to be in a working tree, and be
		// taken out of one.
		add(&r.try, job{dir: a.Dir})
	}
	// Two agents can be in one folder, whose job is then under way already.
	return jobs, next, hold
}

var errMoved = errors.New("rex events: the tab moved to another session")

// setView takes in what Rex answered about the view.
func (m *model) setView(conn int, v view, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if conn != m.conn {
		return
	}
	m.view.done(err, m.limits.spacing, m.limits)
	if err != nil {
		m.stale = true
		return
	}
	m.viewed, m.panes = true, v.panes(m.self)
	for id := range m.blocks {
		if !slices.ContainsFunc(m.panes, func(p pane) bool { return p.id == id }) {
			delete(m.blocks, id)
		}
	}
	if m.drop != nil && m.session != "" && m.session != v.Session {
		m.drop(errMoved) // the events go on for the session it was in
	}
}

// need tells what has to be asked for about the pane id, and when that is, for
// the answer.
func (m *model) need(id string) (record, procs bool, at int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.blocks[id]
	if b == nil {
		return false, false, m.clock // closed
	}
	return !b.hasRecord, b.hasRecord && b.unknown(), m.clock
}

// answer lets take write what Rex answered about the pane id.
func (m *model) answer(conn int, id string, take func(b *block)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if b := m.blocks[id]; b != nil && conn == m.conn {
		take(b)
	}
}

func (m *model) setRecord(conn int, id string, at int, r *record) {
	m.answer(conn, id, func(b *block) {
		if b.recordAt <= at {
			b.record, b.hasRecord = r, true
		}
	})
}

func (m *model) setProcs(conn int, id string, at int, p processes) {
	m.answer(conn, id, func(b *block) {
		if b.procsAt <= at {
			m.newProcs(b, p)
		}
	})
}

// now is the time of m, for an answer that is asked for from here on.
func (m *model) now() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.clock
}

// setShells ends the job j, and takes in what the shells run.
func (m *model) setShells(j job, at int, shells []shell, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j.conn != m.conn {
		return
	}
	// One failure can be of a pane that just closed. After a second one what
	// was found before is too old to go by.
	again := err != nil && m.look.err != nil
	if err != nil {
		shells = j.shells
	}
	old := false
	for _, s := range shells {
		b := m.blocks[s.block]
		if b == nil {
			continue
		}
		switch {
		case err != nil:
			b.looked, b.tty = true, ""
			b.hasBegan = b.hasBegan && !again
		case b.procsAt > at:
			old = true // it may be of what was there before
		default:
			b.looked, b.began, b.hasBegan, b.tty = true, s.began, true, s.tty
		}
	}
	m.look.done(err, m.limits.shells, m.limits)
	if old {
		m.look.sooner(m.limits)
	}
}

// asked ends the job for the pane id.
func (m *model) asked(conn int, id string, err error) {
	m.answer(conn, id, func(b *block) { b.try.done(err, m.limits.spacing, m.limits) })
}

// setRoot takes in the root of dir, and tells whether it is the first failure.
func (m *model) setRoot(conn int, dir, path string, err error) (failed bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.roots[dir]
	if r == nil || conn != m.conn {
		return false
	}
	failed = err != nil && r.try.err == nil
	r.try.done(err, m.limits.roots, m.limits)
	r.path, r.known = path, err == nil
	return failed
}

// list are the agents, and why some may be missing. ok is false when the panes
// of this connection are not known yet.
func (m *model) list() (agents []Agent, ok bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.agents(), m.viewed, m.failure()
}

// agents are the agents that enough is known of.
func (m *model) agents() (agents []Agent) {
	for _, p := range m.panes {
		b := m.blocks[p.id]
		if b == nil || b.unknown() {
			continue
		}
		app, agent := b.record.app()
		if !agent {
			continue
		}
		if b.asksShell(p) && !b.hasBegan {
			continue
		}
		there, sure := b.procs.runs(b.record, p.local, b.began)
		if !there {
			continue
		}
		a := Agent{Block: p.id, Label: p.label, App: app, Tab: p.tab, State: b.record.State.known()}
		if p.local && sure {
			a.Dir = b.procs.dir()
		}
		if r := m.roots[a.Dir]; r != nil && r.known {
			a.Root, a.RootKnown = r.path, true
		}
		agents = append(agents, a)
	}
	return agents
}

// failure is what still cannot be had. What an event told in the meantime is
// no part of it.
func (m *model) failure() error {
	if m.view.err != nil {
		return m.view.err
	}
	var first error
	n := 0
	for _, p := range m.panes {
		b := m.blocks[p.id]
		if b == nil {
			continue
		}
		var err error
		switch {
		case b.unknown():
			err = b.try.err
		case b.asksShell(p) && !b.hasBegan:
			err = m.look.err
		}
		if err != nil {
			n++
			first = cmp.Or(first, err)
		}
	}
	switch n {
	case 0:
		return nil
	case 1:
		return fmt.Errorf("a pane did not answer: %w", first)
	}
	return fmt.Errorf("%d panes did not answer: %w", n, first)
}
