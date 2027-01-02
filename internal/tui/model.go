package tui

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/diffpane"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/listpane"
	"github.com/babarot/rexiew/internal/tui/prpane"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// model is the state of the screen.
type model struct {
	// mu is held by whoever has the model, and all in it that is for one
	// goroutine. That is the event loop until ended is set, and then the one
	// that saves the comments for the last time.
	mu    sync.Mutex
	ended bool

	log      *slog.Logger
	jobs     *jobs
	settings settings
	config   ConfigFile
	// configPath is where that is, as the user is told it.
	configPath text.Line
	// keyed is when a key was pressed last, and keysOn for the keys to become
	// those of the config file.
	keyed   time.Time
	keysOn  timer
	version string

	width, height int
	pen           draw.Pen
	terminal      theme.Terminal
	theme         *theme.Theme

	// over is the popup that is open, or nil.
	over popup

	tabs
	all all
	pr  pulls
	review
	rendering
	scoping
	turns turns
	comments
	drafts drafts
	sent   records
	following
	seeking
	searching
	editing
	looking looking
	steady  steady
	news    news
	out     outgoing
	message message
	drag    drag
	turning turning
	dragOn  timer // for what a drag does by itself, and ends with it

	asking  question
	askOver timer
	// askedBy is the key press that asked it, which cannot answer it too.
	askedBy int
	presses int // the number of the last key press
	// touched counts the keys, pastes and presses of the mouse, to know whether
	// the user went on while an answer was on its way.
	touched int
	pressNo int // of the one that is being done

	// listSide is where the list is, and infoSide where the info pane is that
	// the PR tab has in its place. Ask side for the one on the screen. hidden
	// tells that neither is shown.
	listSide, infoSide string
	hidden             bool
	// inList tells that the list has the focus. Ask listFocused, since a list
	// that is not on the screen cannot have it.
	inList bool
	size   listSize

	tap timer // for the second press in the list of the PR tab on a narrow screen

	// held are the keys pressed while there was nothing for them to act on
	// yet.
	held []heldKey

	trip  trip
	trips int   // how many there were
	limit timer // for one that keys are held for
}

func newModel(ctx context.Context, o Options) (*model, error) {
	m := &model{
		log:      o.Log,
		jobs:     newJobs(ctx, o.Log),
		settings: settings{Settings: o.Settings, file: o.Settings, problems: o.Problems},
		config:   o.Config, configPath: text.Name(o.ConfigPath),
		version:  o.Version,
		listSide: o.Settings.FileList.Position,
		infoSide: o.Settings.PRInfo.Position,
		review:   review{reader: o.Changes, files: o.Files},
		all:      all{from: o.AllFiles},
		pr:       pulls{from: o.PRs, browser: o.Browser, color: o.Colorer},
		turns:    turns{from: o.Turns, heard: o.Turns == nil},
		scoping: scoping{refs: o.Refs, view: comment.View{Scope: comment.Uncommitted}, known: map[comment.View]picked{},
			kept: map[comment.Scope]map[string]diffpane.Place{}},
		rendering: rendering{rendered: o.Settings.Start.Markdown == config.MarkdownRendered},
		comments:  comments{store: o.Comments, set: comment.NewSet(time.Now), lost: map[string]bool{}},
		drafts:    drafts{file: o.Drafts},
		sent:      records{store: o.Sent, set: comment.NewSet(time.Now)},
		following: following{tree: o.Worktree},
		searching: searching{searcher: o.Search},
		editing:   editing{editor: o.Editor},
		news:      news{from: o.Releases, how: o.HowToUpdate},
		out:       outgoing{agents: o.Agents, why: o.NoAgents, beside: o.Beside, root: o.Root, over: make(chan sent, 1)},
		size:      listSize{store: o.Store, columns: o.Kept.ListWidth, rows: o.Kept.ListHeight},
	}
	if m.out.agents == nil && m.out.why == nil {
		m.out.why = errors.New("no agents here")
	}
	t, err := m.chooseTheme()
	if err != nil {
		return nil, err
	}
	m.theme = t
	m.pr.pane, m.pr.blank = prpane.New(t), diffpane.New(t, o.Settings.Diff)
	here, away := newSheets(t, o.Settings.Diff)
	m.desk = desk{sheet: here, list: listpane.New(t), places: map[string]diffpane.Place{}}
	m.folded = map[string]bool{}
	if o.Settings.Diff.Files == config.FilesAll {
		m.stack = &stack{folded: m.folded}
	}
	m.away = desk{sheet: away, list: listpane.NewPlain(t), places: map[string]diffpane.Place{}}
	return m, nil
}

// Init asks for what the screen is drawn from.
func (m *model) Init() tea.Cmd {
	return tea.Batch(m.start(), m.load(), m.loadSent(), m.nextAgents(), m.nextTurn(), m.nextRefs(), m.nextConfig(), m.startReleases(), m.waitForSpinner(), m.askTerminal())
}

// Update takes in one message.
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	defer logPanic(m.log)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ended {
		return m, nil
	}
	m.noticed()
	cmd := tea.Batch(m.take(msg), m.goOn())
	// What was taken in can have been what held keys were waiting for.
	for len(m.held) > 0 && !m.waiting() && !m.needsLines(m.held[0].name) {
		key := m.held[0]
		m.held = m.held[1:]
		cmd = tea.Batch(cmd, m.pressHeld(key), m.goOn())
		if m.opening { // the rest was typed for the editor
			m.held = nil
		}
	}
	cmd = tea.Batch(cmd, m.arrange())
	m.endSteady()
	m.notices()
	return m, tea.Batch(cmd, m.keepDraft())
}

// goOn does what can be done now that a message was taken in.
func (m *model) goOn() tea.Cmd {
	return tea.Batch(m.bringIn(), m.bringInAll(), m.renderAll(), m.readStack(), m.landed(), m.arriveVisit(), m.lookElsewhere(), m.takeKeys(), m.tellNews())
}

// isModifier tells whether a key is one that only changes what the next one is. A
// terminal on Windows tells of these too, and shift before a second Q would take
// back the first.
func isModifier(k tea.Key) bool {
	return k.Code >= tea.KeyLeftShift && k.Code <= tea.KeyIsoLevel5Shift || k.Code == tea.KeyCapsLock
}

func (m *model) take(msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyPressMsg); ok && isModifier(k.Key()) {
		return nil
	}
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg, tea.MouseClickMsg, tea.MouseWheelMsg, tea.WindowSizeMsg:
		m.steady.on = false // what it does is to be seen
	}
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg:
		m.touched++
		m.keyed = time.Now()
		if m.asking.what == askOpen { // that is for the mouse
			m.asking = question{}
		}
	case tea.MouseClickMsg:
		m.touched++
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		over := m.onRelease() // where it was pressed is elsewhere now
		m.width, m.height = msg.Width, msg.Height
		return over
	case timeUpMsg:
		return onTimeUp(msg)
	case tea.KeyPressMsg:
		return tea.Batch(m.lostRelease(), m.onKey(msg.Key()))
	case tea.PasteMsg:
		return tea.Batch(m.lostRelease(), m.onPaste(msg.Content))
	case tea.MouseClickMsg:
		m.message.drops = false
		return m.onClick(msg.Mouse())
	case tea.MouseMotionMsg:
		if msg.Button != tea.MouseLeft {
			return m.lostRelease()
		}
		return m.onDrag(msg.Mouse())
	case tea.MouseReleaseMsg:
		return tea.Batch(m.copyPicked(), m.onRelease())
	case tea.MouseWheelMsg:
		return m.onWheel(msg.Mouse())

	case updateMsg:
		return m.onRead(msg.Update)
	case baseMsg:
		return m.onBase(msg)
	case savedBaseMsg:
		return m.onSavedBase(msg)
	case branchesMsg:
		return m.onBranches(msg)
	case revisionMsg:
		m.onRevision(msg)
	case historyMsg:
		m.onHistory(msg)
	case allNamesMsg:
		return m.onAllNames(msg)
	case filesMsg:
		return m.onFiles(msg)
	case foundMsg:
		return m.onFound(msg)
	case previewMsg:
		return m.onPreview(msg)
	case previewColorsMsg:
		m.onPreviewColors(msg)
	case editorMsg:
		return m.onEditor(msg)
	case editedMsg:
		return m.onEdited(msg)
	case readConfigMsg:
		return m.takeConfig(msg.file)
	case followedMsg:
		return m.onFollowed(msg)
	case lookedMsg:
		return m.onLooked(msg)
	case loadedMsg:
		return m.onLoaded(msg)
	case nextCommentsMsg:
		return m.onNextComments(msg)
	case keptDraftMsg:
		return m.onKeptDraft(msg)
	case retryDraftMsg:
		m.drafts.at = unkept{} // keepDraft sees to it
	case savedCommentsMsg:
		return m.onSavedComments(msg)
	case sentLoadedMsg:
		return m.onLoadedSent(msg)
	case sentSavedMsg:
		return m.onSavedSent(msg)
	case sentRetryMsg:
		m.sent.retrying = false
		return m.saveSent()
	case retryMsg:
		m.retrying = false
		return m.saveComments()
	case cleanMsg:
		return m.clean()
	case agentsMsg:
		return m.onAgents(msg)
	case askedMsg:
		return m.onAsked(msg)
	case sentMsg:
		return m.onSent()
	case focusedMsg:
		return m.onFocused(msg)
	case copiedMsg:
		return m.onCopied(msg)
	case refsMsg:
		return m.onRefs()
	case placedMsg:
		return m.onPlaced(msg)
	case pulledMsg:
		return m.onPulled(msg)
	case browsedMsg:
		return m.onBrowsed(msg)
	case tracedMsg:
		return m.onTraced(msg)
	case turnMsg:
		return m.onTurn(msg)
	case allMsg:
		m.onAll(msg)
	case openedMsg:
		return m.onOpened(msg)
	case openedToMsg:
		return m.onOpenedTo(msg)
	case relistedMsg:
		m.all.relisted = msg.list
	case wholeMsg:
		return m.onWhole(msg)
	case textMsg:
		return m.onText(msg)
	case colorsMsg:
		m.onColors(msg)
	case markdownMsg:
		m.onMarkdown(msg)
	case codeMsg:
		m.onCode(msg)
	case configMsg:
		return m.onConfig(msg)
	case savedConfigMsg:
		return m.onSavedConfig(msg)
	case savedMsg:
		return m.onSaved(msg)
	case startedMsg:
		return m.onStarted(msg)
	case lookHourMsg:
		return tea.Batch(m.lookForRelease(), m.nextLook())
	case lookedReleaseMsg:
		return m.readReleases()
	case releasesMsg:
		m.onReleases(msg)
	case claimedMsg:
		m.news.mine = msg.version
	case notesMsg:
		m.onNotes(msg)

	case tea.FocusMsg: // another pane can have been opened with a new version
		return m.readReleases()

	case tea.ModeReportMsg:
		// Bubble Tea counts an emoji of several characters as one from here
		// on, and so must whatever draws.
		if msg.Mode == ansi.ModeUnicodeCore && !msg.Value.IsNotRecognized() && !msg.Value.IsPermanentlyReset() {
			m.setPen(draw.Pen{Widths: ansi.GraphemeWidth})
		}
	case uv.DarkColorSchemeEvent:
		return m.onScheme(true)
	case uv.LightColorSchemeEvent:
		return m.onScheme(false)
	case tea.BackgroundColorMsg:
		m.terminal.Background = msg.Color
		return m.retheme()
	case tea.ForegroundColorMsg:
		m.terminal.Foreground = msg.Color
		return m.retheme()
	case uv.UnknownOscEvent:
		return m.onOSC(string(msg))
	}
	return nil
}

func (m *model) setPen(p draw.Pen) {
	m.pen = p
	for _, s := range m.sheets() {
		s.diff.SetPen(p)
	}
	m.pr.pane.SetPen(p)
	m.pr.blank.SetPen(p)
	for _, l := range m.lists() {
		l.SetPen(p)
	}
	switch over := m.over.(type) {
	case *keysPopup:
		over.help.SetPen(p)
	case *notesPopup:
		over.pane.SetPen(p)
	case *basesPopup:
		over.filter.SetPen(p)
	case *searchPopup:
		over.field.SetPen(p)
		over.preview.pane.SetPen(p)
	}
	if m.bar != nil {
		m.bar.field.SetPen(p)
	}
}

// View is the screen as the terminal is to show it.
func (m *model) View() tea.View {
	defer logPanic(m.log)
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.drawn()
	v := tea.NewView(p.String())
	if p.cursor != nil {
		v.Cursor = tea.NewCursor(p.cursor.X, p.cursor.Y)
	}
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.ReportFocus = true
	// Without this a terminal may tell of ? as shift and /.
	v.KeyboardEnhancements.ReportAlternateKeys = true
	v.ProgramStatus = m.status()
	return v
}
