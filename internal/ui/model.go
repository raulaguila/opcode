package ui

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/raulaguila/opcode/internal/app"
	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/agent"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/llm/tools/shell"
	"github.com/raulaguila/opcode/internal/logging"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/permission"
	"github.com/raulaguila/opcode/internal/pubsub"
	"github.com/raulaguila/opcode/internal/session"
	"github.com/raulaguila/opcode/internal/ui/styles"
	"github.com/raulaguila/opcode/internal/ui/theme"
	"github.com/raulaguila/opcode/internal/workflow"
)

// Model is the conversation screen: header, transcript, composer and footer.
type Model struct {
	app      *app.App
	session  session.Session
	messages []message.Message

	width, height int
	transcript    viewport.Model
	composer      textarea.Model
	follow        bool // keep the transcript pinned to its end
	selection     *chatSelection
	processes     []tools.ProcessSnapshot
	processPorts  map[string]string                                       // the port each running process announced
	panelHits     []panelHit                                              // the panel's clickable rows, as last drawn
	queued        []agent.QueuedInstruction                               // messages waiting for the run, for the work panel
	zones         struct{ title, model, approval, queue, changes [2]int } // clickable columns, as last drawn
	changes       struct {                                                // changedFiles, summed once per transcript version
		files          []changedFile
		version, count int
		session        string
	}
	processVersion int
	shiftEnter     bool // the terminal tells Shift+Enter from Enter

	mode     string // ask, plan or execute
	busy     bool
	started  time.Time
	approval *permission.PermissionRequest
	policy   permission.ApprovalPolicy
	notice   string
	retry    string
	info     string   // a passing confirmation, shown in the footer
	dialog   floating // the panel floating over the screen, if any
	foldPlan bool     // the plan shows unless you fold it
	question *question
	task     workflow.Task

	failure     error  // why the last run stopped, until dismissed
	showFailure bool   // the raw reason, on request
	lastText    string // the last message sent, for resuming
	recall      int    // how many sent messages back ↑ has gone; 0 is the draft
	draft       string // what was typed before ↑ recalled a message

	failed        map[string]bool // conversations whose last run stopped on an error
	fullDiff      bool            // the approval shows its whole diff (T)
	laterQuestion string          // a question put away to answer later (Esc)
	recent        []string        // palette commands used last, this run

	blocks       map[string]renderedBlock // messages already drawn, by ID
	live         styles.MarkdownCache     // the streaming reply's settled blocks
	ticking      bool                     // a clock tick is scheduled
	version      int                      // bumped whenever messages change
	paintKey     paintKey                 // what the painted transcript was drawn from
	rows         []string                 // its rows, painted to the width
	blank        []string                 // empty lines, as many as rows, for the viewport
	activity     string                   // what the run is doing, for the footer
	behind       string                   // the screen under the open panel
	dimmed       string                   // and the same, receded
	painted      map[string]string        // transcript rows padded to the width, by row
	paintedWidth int

	mention     []string  // files matching the @ being typed
	mentionPick int       // the one Tab or Enter inserts
	files       []string  // the workspace's files, for @
	filesAt     time.Time // when files was listed
	listing     bool      // a listing is on its way
	found       []string  // a search's matches, when the listing stopped short
	foundFor    string    // the query they match
}

type tickMsg struct{}

// New builds the screen; an initial session resumes that conversation.
func New(a *app.App, initial ...session.Session) *Model {
	if a != nil && a.Questions != nil {
		// This interface answers the agent's questions, so the agent may ask them.
		a.Questions.SetInteractive(true)
	}
	composer := textarea.New()
	composer.Prompt = ""
	composer.ShowLineNumbers = false
	composer.CharLimit = -1
	composer.SetHeight(1)
	styles := composer.Styles()
	for _, s := range []*textarea.StyleState{&styles.Focused, &styles.Blurred} {
		s.Base = on(P.Ground, P.Text)
		s.Text = on(P.Ground, P.Text)
		s.CursorLine = on(P.Ground, P.Text)
		s.Placeholder = on(P.Ground, P.Faint)
		s.EndOfBuffer = on(P.Ground, P.Ground)
	}
	composer.SetStyles(styles)
	composer.Focus()

	// Markdown reuses the shared renderer; its palette is the closest theme.
	// Preview only: the user's saved theme is never rewritten.
	_ = theme.PreviewTheme("tokyonight")
	theme.UseGround()
	m := &Model{app: a, composer: composer, transcript: viewport.New(), follow: true, mode: "execute", policy: permission.ApprovalSandboxed}
	if cfg := config.Get(); cfg != nil {
		m.mode = cfg.Runtime.Defaults().Mode
	}
	if len(initial) > 0 {
		m.session = initial[0]
		if a != nil && a.Messages != nil {
			var err error
			if m.messages, err = a.Messages.List(context.Background(), m.session.ID); err != nil {
				m.notice = textFor("Não foi possível ler a conversa: ", "Could not read the conversation: ") + err.Error()
			}
			m.messages = shownAll(m.messages)
			m.setApproval(m.policy)
			m.poll()
			m.noticeInterrupted()
		}
	}
	return m
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(textarea.Blink, func() tea.Msg { return sandboxMsg{err: shell.SandboxProblem()} })
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if cmd, ok := m.settingsMessage(msg); ok {
		return m, cmd
	}
	// A hosted settings dialog also hears its own async results.
	var hostedCmd tea.Cmd
	if h, ok := m.dialog.(*hosted); ok {
		switch msg.(type) {
		case tea.KeyPressMsg, tea.PasteMsg, tea.MouseMsg, tea.WindowSizeMsg:
		default:
			hostedCmd = h.forward(msg)
		}
	}
	model, cmd := m.update(msg)
	return model, tea.Batch(hostedCmd, cmd)
}

func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if cmd, handled := m.input(msg); handled {
		return m, cmd
	}
	if cmd, handled := m.backgroundResult(msg); handled {
		return m, cmd
	}
	if cmd, handled := m.serviceEvent(msg); handled {
		return m, cmd
	}
	m.refresh()
	return m, nil
}

// input handles what the terminal sends.
func (m *Model) input(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case tea.KeyboardEnhancementsMsg:
		m.shiftEnter = msg.Flags != 0
	case tea.WindowSizeMsg:
		return m.resized(msg), true
	case tea.MouseMsg:
		return m.mouse(msg), true
	case tea.KeyPressMsg:
		cmd := m.key(msg)
		if d, ok := m.dialog.(*sessionsDialog); ok {
			cmd = tea.Batch(cmd, d.wanted(m))
		}
		return cmd, true
	case tea.PasteMsg:
		// Pasted text, newlines included, lands in the draft; it never sends.
		if d, ok := m.dialog.(interface{ paste(string) }); ok {
			d.paste(strings.TrimSpace(msg.Content))
			return nil, true
		}
		m.composer.InsertString(msg.Content)
		m.layout()
	default:
		return nil, false
	}
	return nil, true
}

func (m *Model) resized(msg tea.WindowSizeMsg) tea.Cmd {
	m.selection = nil
	first := m.width == 0
	m.width, m.height = msg.Width, msg.Height
	m.layout()
	if h, ok := m.dialog.(*hosted); ok {
		return h.forward(msg)
	}
	// With no model yet, the first screen picks one, or sets up a connection
	// when none can offer it.
	if first && m.dialog == nil && !m.hasModel() {
		if hasConnection() {
			return m.openModels()
		}
		return m.openProviderForm("")
	}
	return nil
}

func (m *Model) mouse(msg tea.MouseMsg) tea.Cmd {
	if m.selectionMouse(msg) {
		return nil
	}
	if _, ok := m.dialog.(*hosted); ok {
		return m.hostedMouse(msg)
	}
	if click, ok := msg.(tea.MouseClickMsg); ok && click.Button == tea.MouseLeft && m.dialog == nil {
		return m.click(click.X, click.Y)
	}
	if wheel, ok := msg.(tea.MouseWheelMsg); ok {
		var cmd tea.Cmd
		m.transcript, cmd = m.transcript.Update(wheel)
		m.follow = m.transcript.AtBottom()
		return cmd
	}
	return nil
}

// backgroundResult takes in what the screen's own commands bring back.
func (m *Model) backgroundResult(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case sandboxMsg:
		m.sandboxResult(msg)
		return nil, true
	case chatCopyMsg:
		return m.copiedChat(msg), true
	case previewMsg:
		if d, ok := m.dialog.(*sessionsDialog); ok {
			d.previews[msg.id] = msg.look
		}
	case tickMsg:
		return m.ticked(), true
	case filesMsg:
		m.files, m.filesAt, m.listing = msg, time.Now(), false
		m.found, m.foundFor = nil, "" // searched against the older listing
		m.findMention()
		m.layout()
	case searchMsg:
		return m.search(string(msg)), true
	case foundMsg:
		if current, ok := m.mentionToken(); ok && strings.Contains(strings.ToLower(current), strings.ToLower(msg.query)) {
			m.found, m.foundFor = msg.files, msg.query
			m.findMention()
			m.layout()
		}
	case catalogMsg:
		if picker, ok := m.dialog.(*modelPicker); ok {
			picker.accept(m, msg)
		}
	case probeMsg:
		if panel, ok := m.dialog.(*settingsPanel); ok {
			panel.probes[msg.provider] = msg
		}
	default:
		return nil, false
	}
	return nil, true
}

func (m *Model) ticked() tea.Cmd {
	m.ticking = false
	m.poll()
	// The final event can arrive before the agent marks the session free.
	if m.app != nil && m.app.CoderAgent != nil {
		m.busy = m.app.CoderAgent.IsSessionBusy(m.session.ID)
	}
	if m.busy || m.runningProcesses() {
		m.refresh() // a running step counts its seconds
		return m.tick()
	}
	return nil
}

// serviceEvent follows the application's services; a handled event returns
// without the repaint every other message ends in.
func (m *Model) serviceEvent(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case commandStoppedMsg:
		if msg.session == m.session.ID {
			if msg.err != nil {
				m.notice = msg.err.Error()
			} else {
				m.info = textFor("Comando interrompido", "Command stopped")
			}
			m.pollProcesses()
		}
	case reviewedMsg:
		m.reviewed(msg)
	case pubsub.Event[logging.LogMessage]:
		// Persistent warnings say why a run waits, such as a provider retry.
		if msg.Payload.Persist && msg.Payload.Level == "warn" {
			m.retry = msg.Payload.Message
		}
	case pubsub.Event[message.Message]:
		m.retry = ""
		m.upsert(msg)
		if msg.Payload.Role == message.Tool { // a tool result may have changed the plan
			m.poll()
		}
	case pubsub.Event[session.Session]:
		if msg.Payload.ID == m.session.ID {
			m.session = msg.Payload
		}
	case pubsub.Event[permission.PermissionRequest]:
		if msg.Payload.SessionID == m.session.ID {
			request := msg.Payload
			m.approval = &request
			m.layout()
		}
	case pubsub.Event[agent.AgentEvent]:
		return m.agentEvent(msg.Payload)
	}
	return nil, false
}

func (m *Model) agentEvent(event agent.AgentEvent) (tea.Cmd, bool) {
	if event.Type != agent.AgentEventTypeError && !event.Done && event.Type != agent.AgentEventTypeResponse {
		return nil, false
	}
	m.retry, m.busy = "", m.app.CoderAgent != nil && m.app.CoderAgent.IsSessionBusy(m.session.ID)
	cancelled := errors.Is(event.Error, agent.ErrRequestCancelled)
	switch {
	case cancelled:
		m.info = textFor("Execução cancelada · rascunho preservado", "Run cancelled · draft kept")
	case event.Error != nil:
		m.failure = event.Error
		if m.failed == nil {
			m.failed = map[string]bool{}
		}
		m.failed[cmp.Or(event.SessionID, event.Message.SessionID, m.session.ID)] = true
	}
	m.poll()
	if !m.busy {
		return m.tick(), true // confirm the session settled
	}
	return nil, false
}

func clearDraftHint() string {
	return textFor("Esc de novo apaga o rascunho", "Esc again clears the draft")
}

func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	if msg.String() != "esc" && m.info == clearDraftHint() {
		m.info = "" // any other key disarms the second Esc
	}
	if cmd, handled := m.overlayKey(msg); handled {
		return cmd
	}
	if cmd, handled := m.shortcut(msg); handled {
		return cmd
	}
	var cmd tea.Cmd
	before := m.composer.Value()
	m.composer, cmd = m.composer.Update(msg)
	if m.composer.Value() != before {
		m.recall = 0 // an edited message is a new draft
	}
	listing := m.findMention()
	m.layout()
	return tea.Batch(cmd, listing)
}

// overlayKey gives a key to whatever sits above the composer; false leaves it
// to the shortcuts and the composer.
func (m *Model) overlayKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	if d, ok := m.dialog.(*commandDialog); ok {
		cmd, _ := d.key(m, msg)
		return cmd, true
	}
	if m.dialog == nil && msg.String() == binding("terminal") {
		return m.openCommands(), true
	}
	if m.dialog == nil && m.selection != nil {
		if (msg.String() == "ctrl+c" || msg.String() == "ctrl+shift+c") && m.selection.moved {
			return copyChatText(m.selectedText()), true
		}
		if msg.String() == "esc" {
			m.clearSelection()
			return nil, true
		}
	}
	if m.approval != nil && m.dialog == nil {
		// The card arrives mid-sentence: only an empty composer answers it, and
		// Enter never does, so typing on cannot grant anything.
		if strings.TrimSpace(m.composer.Value()) == "" && m.answerApproval(msg.String()) {
			return nil, true
		}
		if msg.String() == "esc" {
			return nil, true // with a draft, Esc neither denies nor cancels the run behind the card
		}
	}
	if m.dialog != nil {
		cmd, _ := m.dialog.key(m, msg)
		return cmd, true
	}
	if m.question != nil && !m.answeringLater() && msg.String() != "ctrl+c" {
		return m.questionKey(msg), true
	}
	if m.answeringLater() && msg.String() == "enter" && strings.TrimSpace(m.composer.Value()) == "" {
		m.laterQuestion = "" // the empty composer's Enter brings the question back
		m.layout()
		return nil, true
	}
	if msg.String() == "enter" && m.approval == nil && strings.TrimSpace(m.composer.Value()) == "" && m.panelShown() && len(m.changedFiles()) > 0 {
		return m.openChanges(), true // the panel's hint: Enter shows the diff
	}
	if m.failure != nil {
		if cmd, ok := m.failureKey(msg.String()); ok {
			return cmd, true
		}
	}
	return nil, len(m.mention) > 0 && m.mentionKey(msg.String()) || m.queueKey(msg.String()) || m.recallKey(msg.String())
}

// shortcut runs the conversation screen's keys; false sends the key to the composer.
func (m *Model) shortcut(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "ctrl+c":
		m.dialog = confirmQuit{}
		return nil, true
	case "ctrl+g": // the queue waits for the run; this sends it in at the next step
		return m.sendQueuedNow(), true
	case binding("commands"):
		return m.openPalette(), true
	case binding("models"):
		return m.openModels(), true
	case binding("sessions"):
		return m.openSessions(), true
	case binding("files"):
		return m.insertMention(), true
	case "f1":
		return m.openHelp(), true
	case "ctrl+n":
		return m.newConversation(), true
	case "/":
		if strings.TrimSpace(m.composer.Value()) == "" {
			return m.openPalette(), true
		}
	case "?":
		if strings.TrimSpace(m.composer.Value()) == "" {
			return m.openHelp(), true
		}
	case "esc":
		if m.busy && m.app.CoderAgent != nil {
			m.app.CoderAgent.Cancel(m.session.ID)
			return nil, true
		}
		// Two presses in a row, so a stray Esc never loses a draft.
		if !m.busy && m.composer.Value() != "" {
			if m.info == clearDraftHint() {
				m.composer.Reset()
				m.recall, m.info = 0, ""
				m.layout()
			} else {
				m.info = clearDraftHint()
			}
		}
		return nil, true
	case "shift+tab":
		m.cycleMode()
		return nil, true
	case "enter":
		return m.submit(), true
	case "alt+enter", "shift+enter", "ctrl+j":
		m.composer.InsertString("\n")
		m.layout()
		return nil, true
	case "alt+up", "alt+down":
		if msg.String() == "alt+up" {
			m.transcript.ScrollUp(3)
		} else {
			m.transcript.ScrollDown(3)
		}
		m.follow = m.transcript.AtBottom()
		return nil, true
	case "pgup", "pgdown":
		var cmd tea.Cmd
		m.transcript, cmd = m.transcript.Update(msg)
		m.follow = m.transcript.AtBottom()
		return cmd, true
	}
	return nil, false
}

// answerApproval maps the numbered buttons (and a/s/d) to the decision; false
// leaves the key to the composer.
func (m *Model) answerApproval(key string) bool {
	request := *m.approval
	switch key {
	case "t", "T":
		m.fullDiff = !m.fullDiff
		m.layout()
		return true
	case "1", "a":
		m.app.Permissions.Grant(request)
	case "2", "s":
		m.app.Permissions.GrantPersistent(request)
	case "3", "d", "esc":
		m.app.Permissions.Deny(request)
	default:
		return false
	}
	m.approval, m.fullDiff = nil, false
	m.layout()
	return true
}

// answeringLater is a pending question put away with Esc.
func (m *Model) answeringLater() bool {
	return m.question != nil && m.laterQuestion == m.question.q.ID
}

func (m *Model) cycleMode() {
	order := []string{"ask", "plan", "execute"}
	next := order[(slices.Index(order, m.mode)+1)%len(order)]
	if m.app == nil {
		m.mode = next
		return
	}
	m.setMode(next)
}

func (m *Model) submit() tea.Cmd {
	text := strings.TrimSpace(m.composer.Value())
	if text == "" || m.app == nil || m.app.CoderAgent == nil {
		return nil
	}
	ctx := context.Background()
	fresh := m.session.ID == ""
	// Nothing was sent, so nothing of a conversation may stay behind.
	fail := func(err error) tea.Cmd {
		m.notice = err.Error()
		if fresh {
			_ = m.app.Sessions.Delete(ctx, m.session.ID)
			m.session = session.Session{}
		}
		return nil
	}
	if fresh {
		created, err := m.app.Sessions.Create(ctx, config.Text("Nova conversa", "New conversation"))
		if err != nil {
			m.notice = err.Error()
			return nil
		}
		m.session = created
		if err := m.app.CoderAgent.SetMode(ctx, m.session.ID, workflow.Mode(m.mode)); err != nil {
			return fail(err) // the message waits in the composer
		}
		m.setApproval(m.policy)
	}
	handled, err := m.invokeCommand(ctx, text)
	if !handled && err == nil {
		_, _, err = m.app.CoderAgent.Submit(ctx, m.session.ID, text)
	}
	if err != nil {
		return fail(err)
	}
	m.markLast()
	m.composer.Reset()
	m.recall, m.draft = 0, ""
	m.lastText, m.failure, m.info = text, nil, ""
	delete(m.failed, m.session.ID)
	m.busy, m.started, m.notice, m.follow = true, time.Now(), "", true
	m.layout()
	return m.tick()
}

// tick schedules the next clock update, one at a time, on the second the
// run's elapsed time turns, so the footer counts every second.
func (m *Model) tick() tea.Cmd {
	if m.ticking {
		return nil
	}
	m.ticking = true
	delay := time.Second - time.Since(m.started)%time.Second
	return tea.Tick(delay, func(time.Time) tea.Msg { return tickMsg{} })
}

// shown keeps of a message what the screen draws, for the whole session:
// no image bytes or provider state, and tool output only where the
// transcript shows it (commands and answered questions); the rest stays in
// the database, where export and the agent read it. tool names a call ID
// (results rarely carry their tool's name).
func shown(msg message.Message, tool func(id string) string) message.Message {
	msg = message.HistorySnapshot(msg)
	for i, part := range msg.Parts {
		result, ok := part.(message.ToolResult)
		if !ok || result.Content == "" {
			continue
		}
		switch cmp.Or(result.Name, tool(result.ToolCallID)) {
		case "", "bash", "process_start", "ask_user_question", "ask_user_questions":
		default:
			result.Content = ""
			msg.Parts[i] = result
		}
	}
	return msg
}

// callNames maps each tool call in messages to its tool.
func callNames(messages []message.Message) func(string) string {
	names := map[string]string{}
	for _, msg := range messages {
		for _, call := range msg.ToolCalls() {
			names[call.ID] = call.Name
		}
	}
	return func(id string) string { return names[id] }
}

func shownAll(messages []message.Message) []message.Message {
	tool := callNames(messages)
	for i := range messages {
		messages[i] = shown(messages[i], tool)
	}
	return messages
}

// upsert keeps this conversation's messages in order as they stream.
func (m *Model) upsert(event pubsub.Event[message.Message]) {
	msg := event.Payload
	if len(msg.ToolResults()) > 0 { // the calls answered sit in earlier messages
		msg = shown(msg, callNames(m.messages))
	} else {
		msg = message.HistorySnapshot(msg)
	}
	if msg.SessionID != m.session.ID || m.session.ID == "" {
		return
	}
	index := slices.IndexFunc(m.messages, func(existing message.Message) bool { return existing.ID == msg.ID })
	switch {
	case event.Type == pubsub.DeletedEvent && index >= 0:
		m.messages = slices.Delete(m.messages, index, index+1)
		m.version++
	case index >= 0:
		m.messages[index] = msg
		m.version++
	case event.Type != pubsub.DeletedEvent:
		m.messages = append(m.messages, msg)
		m.version++
	}
}

// layout sizes the transcript to what the header, composer, any approval
// and the footer leave.
func (m *Model) layout() {
	if m.width == 0 {
		return
	}
	lines := strings.Count(m.composer.Value(), "\n") + 1
	m.composer.SetWidth(max(1, m.chatWidth()-8))
	m.composer.SetHeight(min(6, max(1, lines)))
	used := headerRows + m.composerRows() + len(m.mention) + footerRows
	if work := m.workView(); work != "" {
		used += strings.Count(work, "\n") + 1
	}
	m.transcript.SetWidth(m.chatWidth())
	m.transcript.SetHeight(max(1, m.height-used))
	m.refresh()
}

// paintKey is everything the transcript is drawn from besides its width.
type paintKey struct {
	version, count, width, prose int
	processVersion               int
	second                       int64
	head                         *message.Message
	failure                      error
	showFailure, waiting, model  bool
	process                      bool
}

func (m *Model) refresh() {
	if m.width == 0 {
		return
	}
	if m.selection != nil && m.selection.session != m.session.ID {
		m.selection = nil
	}
	// Every row is painted to the edge so no terminal background shows
	// through; rows painted last time are reused.
	// Typing and resizing the composer change nothing the transcript shows,
	// so it is built again only when one of those things changed.
	width := m.chatWidth()
	key := paintKey{version: m.version, count: len(m.messages), width: width, failure: m.failure, showFailure: m.showFailure, waiting: m.approval != nil, model: m.hasModel()}
	key.processVersion = m.processVersion
	// Only a running step shows a seconds count; while the reply streams,
	// each update already bumps the version, so the clock alone redraws nothing.
	if m.busy && m.activity != "" || m.runningProcesses() {
		key.second = time.Now().Unix()
	}
	if len(m.messages) > 0 {
		key.head = &m.messages[0] // a list replaced wholesale, even without a version bump
	}
	if cfg := config.Get(); cfg != nil {
		key.prose, key.process = cfg.TUI.ProseWidth, cfg.Preferences.ProcessVisible()
	}
	if key == m.paintKey && m.transcript.Width() == width {
		if m.follow {
			m.transcript.GotoBottom()
		}
		return
	}
	m.paintKey = key
	m.activity = m.doing() // read by every frame's footer; messages change only here
	content := m.renderTranscript(width)
	rows := strings.Split(content, "\n")
	painted := make(map[string]string, len(rows))
	for i, row := range rows {
		line, ok := m.painted[row]
		if !ok {
			line = Line(row, width, P.Ground)
		}
		painted[row], rows[i] = line, line
	}
	if m.paintedWidth == width {
		m.painted = painted
	} else {
		m.painted, m.paintedWidth = nil, width
	}
	m.holdSelection(rows)
	m.rows = rows
	// The viewport keeps only the scroll position: transcriptRows cuts the
	// painted rows itself. Blank lines give it the count without making it
	// measure every row's width on each update.
	for len(m.blank) < len(rows) {
		m.blank = append(m.blank, "")
	}
	m.transcript.SetContentLines(m.blank[:len(rows)])
	if m.follow {
		m.transcript.GotoBottom()
	}
}

// click handles the footer controls, the mode's name on the composer and the
// conversation title, which opens the conversations.
func (m *Model) click(x, y int) tea.Cmd {
	if m.clickPlan(x, y) {
		return nil
	}
	if y >= headerRows && x >= m.chatWidth() && m.panelShown() {
		return m.clickPanel(y - headerRows - 1) // a row of air tops the panel
	}
	in := func(zone [2]int) bool { return zone[1] > zone[0] && x >= zone[0] && x < zone[1] }
	switch y {
	case 0:
		if in(m.zones.title) {
			return m.openSessions()
		}
		if in(m.zones.model) && m.app != nil && m.app.CoderAgent != nil {
			return m.openModels()
		}
	case m.height - 1:
		if in(m.zones.approval) {
			return m.openApproval()
		}
		if in(m.zones.queue) {
			return m.openQueue()
		}
		if in(m.zones.changes) {
			return m.openChanges()
		}
	case m.height - footerRows - m.composerRows():
		if x >= 2 && x < 4+ansi.StringWidth(modeLabel(m.mode)) {
			m.cycleMode()
		}
	}
	return nil
}

// hasConnection says whether some enabled connection can offer models.
func hasConnection() bool {
	for _, c := range connections("") {
		if !c.raw.Disabled {
			return true
		}
	}
	return false
}

// hasModel says whether a model is chosen for the coder.
func (m *Model) hasModel() bool {
	return m.app != nil && m.app.CoderAgent != nil && m.app.CoderAgent.Model().ID != ""
}

// sent is what you wrote in this conversation, oldest first, without repeats
// in a row.
func (m *Model) sent() []string {
	var out []string
	for _, msg := range m.messages {
		if msg.Role != message.User || msg.IsApplication() {
			continue
		}
		if text := strings.TrimSpace(msg.Content().Text); text != "" && (len(out) == 0 || out[len(out)-1] != text) {
			out = append(out, text)
		}
	}
	return out
}

// recallKey walks your sent messages as a shell walks its history: ↑ on the
// composer's first line brings the one before, ↓ on its last line the one
// after, and past the newest the draft comes back.
func (m *Model) recallKey(key string) bool {
	sent := m.sent()
	m.recall = min(m.recall, len(sent)) // another conversation may have fewer
	switch {
	case key == "up" && m.composer.Line() == 0 && m.recall < len(sent):
		if m.recall == 0 {
			m.draft = m.composer.Value()
		}
		m.recall++
		m.composer.SetValue(sent[len(sent)-m.recall])
	case key == "down" && m.recall > 0 && m.composer.Line() == m.composer.LineCount()-1:
		m.recall--
		if m.recall == 0 {
			m.composer.SetValue(m.draft)
		} else {
			m.composer.SetValue(sent[len(sent)-m.recall])
		}
	default:
		return false
	}
	m.layout()
	return true
}
