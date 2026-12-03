package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type screen int

const (
	scrProfiles screen = iota
	scrNewProfile
	scrMain
	scrConfig
	scrConfigEdit
	scrSyncList
	scrFolderPrompt
	scrTask
	scrConfirm
)

const maxTaskLines = 3000

type profileRow struct {
	Profile
	signedIn bool
	mon      monState
}

type menuItem struct{ id, label, desc string } // an empty id marks a heading

// choice is one button of a confirmBox, after the built-in Cancel.
type choice struct {
	label  string
	action func() tea.Cmd
}

type confirmBox struct {
	title, body string
	choices     []choice
	cursor      int // 0 is Cancel, 1.. are choices
	back        screen
}

type model struct {
	width, height int
	screen        screen
	flash         string
	flashErr      bool
	busy          string // shown with a spinner while a monitor action runs
	spin          spinner.Model

	rows      []profileRow
	rowCursor int

	profile     Profile
	signedIn    bool
	mon         monState
	cfg         map[string]string
	needsResync bool
	menuCursor  int

	cfgCursor int
	editing   option
	input     textinput.Model

	ta       textarea.Model
	taOrig   string
	taWarned bool
	syncBack screen // where the sync list editor returns to

	vp            viewport.Model
	task          *task
	taskKind      string
	taskTitle     string
	taskLines     []string
	taskRunning   bool
	taskCancelled bool
	taskErr       error
	plan          plan // filled from the output of a resync preview
	showRaw       bool // preview: show the client's output instead of the plan

	confirm *confirmBox
}

type (
	profilesMsg []profileRow
	tickMsg     struct{}
	monMsg      struct {
		dir      string
		st       monState
		signedIn bool
	}
	monActionMsg struct {
		text string
		err  error
	}
	taskMsg struct {
		id    int
		lines []string
		done  bool
		err   error
	}
	reauthReadyMsg struct {
		paused bool
		err    error
	}
	reauthDoneMsg struct {
		paused bool
		err    error
	}
	removedMsg struct {
		name string
		err  error
	}
)

func newModel() *model {
	sp := spinner.New()
	sp.Spinner = spinner.MiniDot
	sp.Style = lipgloss.NewStyle().Foreground(accent)

	in := textinput.New()
	in.Prompt = "› "
	in.CharLimit = 1024

	ta := textarea.New()
	ta.ShowLineNumbers = true
	ta.CharLimit = 0
	ta.Prompt = ""

	return &model{spin: sp, input: in, ta: ta, vp: viewport.New(0, 0), cfg: map[string]string{}}
}

// ---- commands --------------------------------------------------------------

func loadProfiles() tea.Msg {
	var rows []profileRow
	for _, p := range listProfiles() {
		rows = append(rows, profileRow{p, p.SignedIn(), monitorState(p)})
	}
	return profilesMsg(rows)
}

func tick() tea.Cmd {
	return tea.Tick(3*time.Second, func(time.Time) tea.Msg { return tickMsg{} })
}

func refreshMon(p Profile) tea.Cmd {
	return func() tea.Msg { return monMsg{p.Dir, monitorState(p), p.SignedIn()} }
}

func monitorAction(p Profile, start bool) tea.Cmd {
	return func() tea.Msg {
		if !start {
			if err := stopMonitor(p); err != nil {
				return monActionMsg{err: err}
			}
			return monActionMsg{text: "Background monitor stopped."}
		}
		how, err := startMonitor(p)
		if err != nil {
			return monActionMsg{err: err}
		}
		if how == "standalone" {
			return monActionMsg{text: "Background monitor started. It keeps running after you close this app."}
		}
		return monActionMsg{text: "Background monitor started as a systemd service."}
	}
}

func waitTask(t *task) tea.Cmd {
	return func() tea.Msg {
		msg := taskMsg{id: t.id}
		absorb := func(ev taskEvent) {
			if ev.done {
				msg.done, msg.err = true, ev.err
			} else {
				msg.lines = append(msg.lines, ev.line)
			}
		}
		absorb(<-t.ch)
		for !msg.done && len(msg.lines) < 500 {
			select {
			case ev := <-t.ch:
				absorb(ev)
			default:
				return msg
			}
		}
		return msg
	}
}

func prepReauth(p Profile) tea.Cmd {
	return func() tea.Msg {
		if !monitorState(p).running {
			return reauthReadyMsg{}
		}
		if err := stopMonitor(p); err != nil {
			return reauthReadyMsg{err: err}
		}
		return reauthReadyMsg{paused: true}
	}
}

func removeProfileCmd(p Profile) tea.Cmd {
	return func() tea.Msg { return removedMsg{p.Name, removeProfile(p)} }
}

// signIn hands the terminal to the client's interactive login. It implements
// tea.ExecCommand so the TUI steps aside while it runs.
type signIn struct {
	dir string
	in  io.Reader
	out io.Writer
	err io.Writer
}

func (s *signIn) SetStdin(r io.Reader)  { s.in = r }
func (s *signIn) SetStdout(w io.Writer) { s.out = w }
func (s *signIn) SetStderr(w io.Writer) { s.err = w }

func (s *signIn) Run() error {
	fmt.Fprint(s.out, "Sign in to OneDrive\n"+
		"-------------------\n"+
		"1. Open the link shown below in a web browser and sign in.\n"+
		"2. You will land on a blank page. Copy its full address.\n"+
		"3. Paste the address here and press Enter.\n\n")
	c := exec.Command("onedrive", "--confdir", s.dir, "--reauth")
	c.Stdin, c.Stdout, c.Stderr = s.in, s.out, s.err
	runErr := c.Run()
	fmt.Fprint(s.out, "\nPress Enter to return to OneDrive TUI... ")
	_, _ = bufio.NewReader(s.in).ReadString('\n')
	return runErr
}

// ---- update ----------------------------------------------------------------

func (m *model) Init() tea.Cmd { return tea.Batch(loadProfiles, tick()) }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resize()
		return m, nil

	case spinner.TickMsg:
		if m.busy == "" && !m.taskRunning {
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case tickMsg:
		switch m.screen {
		case scrProfiles:
			return m, tea.Batch(tick(), loadProfiles)
		case scrMain:
			return m, tea.Batch(tick(), refreshMon(m.profile))
		}
		return m, tick()

	case profilesMsg:
		m.rows = msg
		m.rowCursor = min(m.rowCursor, len(m.rows))
		return m, nil

	case monMsg:
		if msg.dir == m.profile.Dir {
			m.mon, m.signedIn = msg.st, msg.signedIn
		}
		return m, nil

	case monActionMsg:
		m.busy = ""
		if msg.err != nil {
			m.setFlash(msg.err.Error(), true)
		} else {
			m.setFlash(msg.text, false)
		}
		return m, refreshMon(m.profile)

	case taskMsg:
		return m, m.onTaskMsg(msg)

	case removedMsg:
		m.busy = ""
		m.screen = scrProfiles
		m.rowCursor = 0
		if msg.err != nil {
			m.setFlash(msg.err.Error(), true)
		} else {
			m.setFlash("Profile “"+msg.name+"” removed. Your files were not touched.", false)
		}
		return m, loadProfiles

	case reauthReadyMsg:
		if msg.err != nil {
			m.busy = ""
			m.setFlash(msg.err.Error(), true)
			return m, nil
		}
		paused := msg.paused
		return m, tea.Exec(&signIn{dir: m.profile.Dir}, func(err error) tea.Msg { return reauthDoneMsg{paused, err} })

	case reauthDoneMsg:
		m.busy = ""
		m.signedIn = m.profile.SignedIn()
		switch {
		case msg.err != nil || !m.signedIn:
			m.setFlash("Sign-in did not complete. You can try again.", true)
		default:
			m.setFlash("Signed in.", false)
		}
		if msg.paused && m.signedIn {
			m.busy = "Starting the background monitor again…"
			return m, tea.Batch(m.spin.Tick, monitorAction(m.profile, true))
		}
		return m, refreshMon(m.profile)

	case tea.KeyMsg:
		return m, m.onKey(msg)
	}

	// Everything else (cursor blink and the like) goes to the focused widget.
	var cmd tea.Cmd
	switch m.screen {
	case scrNewProfile, scrConfigEdit, scrFolderPrompt:
		m.input, cmd = m.input.Update(msg)
	case scrSyncList:
		m.ta, cmd = m.ta.Update(msg)
	}
	return m, cmd
}

func (m *model) onTaskMsg(msg taskMsg) tea.Cmd {
	if m.task == nil || msg.id != m.task.id {
		return nil
	}
	if len(msg.lines) > 0 {
		if m.taskKind == "preview" {
			for _, l := range msg.lines {
				m.plan.add(l)
			}
		}
		m.taskLines = append(m.taskLines, msg.lines...)
		if extra := len(m.taskLines) - maxTaskLines; extra > 0 {
			m.taskLines = m.taskLines[extra:]
		}
		follow := m.vp.AtBottom()
		m.renderTask()
		if follow {
			m.vp.GotoBottom()
		}
	}
	if !msg.done {
		return waitTask(m.task)
	}
	m.taskRunning = false
	m.taskErr = msg.err
	if m.previewReady() {
		m.showRaw = false
		m.renderTask()
		m.vp.GotoTop()
	}
	if m.taskKind == "resync" && msg.err == nil {
		m.needsResync = false
	}
	return refreshMon(m.profile)
}

func (m *model) onKey(key tea.KeyMsg) tea.Cmd {
	m.flash = ""
	k := key.String()

	// Ctrl+C quits, except that it first cancels a running job so the
	// monitor is never left paused.
	if k == "ctrl+c" {
		if m.screen == scrTask && m.taskRunning {
			return m.cancelTask()
		}
		return tea.Quit
	}

	switch m.screen {
	case scrProfiles:
		switch k {
		case "up", "k":
			m.rowCursor = max(m.rowCursor-1, 0)
		case "down", "j":
			m.rowCursor = min(m.rowCursor+1, len(m.rows))
		case "n":
			return m.openNewProfile()
		case "enter":
			if m.rowCursor >= len(m.rows) {
				return m.openNewProfile()
			}
			return m.selectProfile(m.rows[m.rowCursor].Profile)
		case "q", "esc":
			return tea.Quit
		}

	case scrNewProfile:
		switch k {
		case "esc":
			m.screen = scrProfiles
		case "enter":
			name := sanitizeName(m.input.Value())
			if name == "" {
				m.setFlash("Use letters, numbers, - or _ for the profile name.", true)
				return nil
			}
			p := profileFor(configBase(), name)
			if err := os.MkdirAll(p.Dir, 0o700); err != nil {
				m.setFlash(err.Error(), true)
				return nil
			}
			return m.selectProfile(p)
		default:
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(key)
			return cmd
		}

	case scrMain:
		items := m.menu()
		switch k {
		case "up", "k":
			m.moveMenu(items, -1)
		case "down", "j":
			m.moveMenu(items, 1)
		case "enter":
			if m.busy == "" {
				return m.runAction(items[m.menuCursor].id)
			}
		case "esc":
			return m.runAction("switch")
		case "q":
			return tea.Quit
		}

	case scrConfig:
		opt := options[m.cfgCursor]
		switch k {
		case "up", "k":
			m.cfgCursor = max(m.cfgCursor-1, 0)
		case "down", "j":
			m.cfgCursor = min(m.cfgCursor+1, len(options)-1)
		case "enter", " ":
			if opt.kind == kindSyncList {
				return m.openSyncList(scrConfig)
			}
			if opt.kind == kindBool {
				cur := m.cfg[opt.key]
				if cur == "" {
					cur = opt.def
				}
				m.saveOption(opt, strconv.FormatBool(cur != "true"))
				return nil
			}
			m.editing = opt
			m.input.Placeholder = "default: " + opt.def
			m.input.SetValue(m.cfg[opt.key])
			m.input.CursorEnd()
			m.screen = scrConfigEdit
			return m.input.Focus()
		case "d", "backspace", "delete":
			if opt.kind != kindSyncList {
				m.saveOption(opt, "")
			}
		case "esc", "q":
			m.screen = scrMain
		}

	case scrConfigEdit:
		switch k {
		case "esc":
			m.screen = scrConfig
		case "enter":
			val := strings.TrimSpace(m.input.Value())
			if strings.Contains(val, `"`) {
				m.setFlash(`The value cannot contain a " character.`, true)
				return nil
			}
			if m.editing.kind == kindInt && val != "" {
				if n, err := strconv.Atoi(val); err != nil || n < 0 {
					m.setFlash("Enter a whole number, or leave it empty for the default.", true)
					return nil
				}
			}
			m.screen = scrConfig
			m.saveOption(m.editing, val)
		default:
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(key)
			return cmd
		}

	case scrSyncList:
		switch k {
		case "ctrl+s":
			m.saveSyncList()
		case "esc":
			if m.ta.Value() != m.taOrig && !m.taWarned {
				m.taWarned = true
				m.setFlash("You have unsaved changes. Press Esc again to discard them, or Ctrl+S to save.", true)
				return nil
			}
			m.screen = m.syncBack
		default:
			m.taWarned = false
			var cmd tea.Cmd
			m.ta, cmd = m.ta.Update(key)
			return cmd
		}

	case scrFolderPrompt:
		switch k {
		case "esc":
			m.screen = scrMain
		case "enter":
			folder := strings.Trim(strings.TrimSpace(m.input.Value()), "/")
			if folder == "" || strings.Contains(folder, "..") {
				m.setFlash("Enter a folder inside your sync folder, for example Documents/Work.", true)
				return nil
			}
			return m.openTask("folder", "Sync one folder", singleFolderTask(m.profile, folder))
		default:
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(key)
			return cmd
		}

	case scrTask:
		follows := m.taskKind == "logs"
		switch {
		case m.taskRunning && !follows && k == "x":
			return m.cancelTask()
		case m.previewReady() && k == "y":
			return m.openTask("resync", "Full resync", syncTask(m.profile, true))
		case m.previewReady() && k == "tab":
			m.showRaw = !m.showRaw
			m.renderTask()
			m.vp.GotoTop()
			return nil
		case m.previewReady() && k == "enter":
			return nil // starting the resync takes a deliberate "y"
		case (!m.taskRunning || follows) && (k == "esc" || k == "enter" || k == "q"):
			if m.taskRunning {
				m.task.abandon()
				m.taskRunning = false
			}
			if m.previewReady() {
				m.setFlash("Resync cancelled. Nothing was changed.", false)
			}
			m.task = nil
			m.screen = scrMain
			return refreshMon(m.profile)
		default:
			var cmd tea.Cmd
			m.vp, cmd = m.vp.Update(key)
			return cmd
		}

	case scrConfirm:
		c := m.confirm
		switch k {
		case "left", "h", "shift+tab":
			c.cursor = (c.cursor + len(c.choices)) % (len(c.choices) + 1)
		case "right", "l", "tab":
			c.cursor = (c.cursor + 1) % (len(c.choices) + 1)
		case "esc":
			m.screen = c.back
		case "enter":
			if c.cursor > 0 {
				return c.choices[c.cursor-1].action()
			}
			m.screen = c.back
		}
	}
	return nil
}

func (m *model) cancelTask() tea.Cmd {
	if !m.taskCancelled {
		m.taskCancelled = true
		m.task.cancel()
	}
	return nil
}

func (m *model) openNewProfile() tea.Cmd {
	m.input.Placeholder = "for example: work"
	m.input.SetValue("")
	m.screen = scrNewProfile
	return m.input.Focus()
}

func (m *model) selectProfile(p Profile) tea.Cmd {
	m.profile = p
	m.signedIn = p.SignedIn()
	m.mon = monState{}
	m.needsResync = false
	m.busy = ""
	m.reloadConfig()
	m.screen = scrMain

	want := "sync"
	if !m.signedIn {
		want = "auth"
		m.setFlash("This profile is not connected yet. Press Enter on “Sign in” to connect it.", false)
	}
	for i, it := range m.menu() {
		if it.id == want {
			m.menuCursor = i
		}
	}
	return refreshMon(p)
}

func (m *model) reloadConfig() {
	cfg, err := readConfig(m.profile.ConfigFile())
	if err != nil {
		m.setFlash(err.Error(), true)
		cfg = map[string]string{}
	}
	m.cfg = cfg
}

func (m *model) menu() []menuItem {
	toggle := menuItem{"toggle", "Start background monitor", "Keep syncing automatically"}
	if m.mon.running {
		toggle = menuItem{"toggle", "Stop background monitor", "Stop automatic syncing"}
	}
	auth := menuItem{"auth", "Sign in", "Connect this profile to a Microsoft account"}
	if m.signedIn {
		auth = menuItem{"auth", "Sign in again", "Use this if the login has expired"}
	}
	items := []menuItem{
		{"", "Sync", ""},
		{"sync", "Sync now", "Upload and download changes once"},
		{"status", "Check sync status", "See whether anything is waiting to sync"},
		{"storage", "Check storage space", "How much of your OneDrive is used"},
		{"folder", "Sync one folder…", "Sync a single folder inside your sync folder, once"},
		{"resync", "Full resync…", "Rebuild the local database, with optional preview"},
		{"", "Background monitor", ""},
		toggle,
		{"logs", "Live logs", "Watch what the monitor is doing"},
		{"mondetails", "Monitor details", "Service and process information"},
		{"", "Settings", ""},
		{"settings", "Edit settings", "Folders, what to sync, skipping, intervals"},
		{"showconfig", "Show full configuration", "Everything the client is using"},
		{"", "Account", ""},
		auth,
		{"remove", "Remove profile", "Delete this profile from this app and the client"},
		{"switch", "Switch profile", "Manage a different OneDrive account"},
		{"quit", "Quit", ""},
	}
	if m.signedIn {
		for i, it := range items {
			if it.id == "remove" {
				items = append(items[:i], append([]menuItem{{"logout", "Sign out", "Remove the saved login; settings and files are kept"}}, items[i:]...)...)
				break
			}
		}
	}
	return items
}

func (m *model) moveMenu(items []menuItem, step int) {
	for i := m.menuCursor + step; i >= 0 && i < len(items); i += step {
		if items[i].id != "" {
			m.menuCursor = i
			return
		}
	}
}

func (m *model) runAction(id string) tea.Cmd {
	p := m.profile
	needLogin := id == "sync" || id == "resync" || id == "status" || id == "storage" || id == "folder" || id == "toggle" && !m.mon.running
	if needLogin && !m.signedIn {
		m.setFlash("This profile is not connected yet. Choose “Sign in” first.", true)
		return nil
	}

	switch id {
	case "sync":
		return m.openTask(id, "Sync now", syncTask(p, false))
	case "status":
		return m.openTask(id, "Sync status", commandTask("onedrive", "--confdir", p.Dir, "--display-sync-status"))
	case "resync":
		m.confirm = &confirmBox{
			title: "Full resync",
			body: "A full resync throws away the client's local database and rebuilds it from what is in OneDrive now.\n\n" +
				"Preview first does a trial run, lists what would be downloaded, uploaded and deleted, " +
				"and waits for you to approve. It takes about twice as long in total.\n\n" +
				"Resync now starts straight away without showing the list.",
			choices: []choice{
				{"Preview first", func() tea.Cmd {
					return m.openTask("preview", "Full resync › Preview", commandTask("onedrive",
						"--confdir", p.Dir, "--sync", "--resync", "--resync-auth", "--dry-run"))
				}},
				{"Resync now", func() tea.Cmd { return m.openTask("resync", "Full resync", syncTask(p, true)) }},
			},
			cursor: 1, // the harmless option
			back:   scrMain,
		}
		m.screen = scrConfirm
	case "toggle":
		start := !m.mon.running
		m.busy = "Stopping the background monitor…"
		if start {
			m.busy = "Starting the background monitor… (this can take about 15 seconds)"
		}
		return tea.Batch(m.spin.Tick, monitorAction(p, start))
	case "logs":
		return m.openTask(id, "Live logs", logsTask(p))
	case "mondetails":
		return m.openTask(id, "Monitor details", monitorDetailsTask(p))
	case "settings":
		m.reloadConfig()
		m.screen = scrConfig
	case "remove":
		m.confirm = &confirmBox{
			title: "Remove this profile?",
			body: "This removes “" + p.Name + "” from OneDrive TUI and the client: its sign-in, settings, " +
				"sync list and sync database, and its log. The background monitor is stopped.\n\n" +
				"Nothing is deleted from the folder on this computer or from OneDrive. You can add the profile again later, " +
				"but it will need a full resync and a new sign-in.",
			choices: []choice{{"Remove profile", m.startRemove}},
			back:    scrMain,
		}
		m.screen = scrConfirm
	case "storage":
		return m.openTask(id, "Storage space", commandTask("onedrive", "--confdir", p.Dir, "--display-quota"))
	case "folder":
		m.input.Placeholder = "for example: Documents/Work"
		m.input.SetValue("")
		m.screen = scrFolderPrompt
		return m.input.Focus()
	case "logout":
		m.confirm = &confirmBox{
			title: "Sign out?",
			body: "This removes the saved login for this profile. Your settings, sync list and files are kept. " +
				"Sign in again to resume syncing.",
			choices: []choice{{"Sign out", func() tea.Cmd { return m.openTask("logout", "Sign out", logoutTask(p)) }}},
			back:    scrMain,
		}
		m.screen = scrConfirm
	case "showconfig":
		return m.openTask(id, "Full configuration", commandTask("onedrive", "--confdir", p.Dir, "--display-config"))
	case "auth":
		start := func() tea.Cmd {
			m.screen = scrMain
			m.busy = "Preparing sign-in…"
			return tea.Batch(m.spin.Tick, prepReauth(p))
		}
		if !m.signedIn {
			return start()
		}
		m.confirm = &confirmBox{
			title: "Sign in again?",
			body: "This profile is already signed in. Signing in again removes the saved login first, " +
				"so syncing stops until you finish signing in with a web browser.\n\n" +
				"Only do this if the login has expired or you want to switch accounts.",
			choices: []choice{{"Sign in again", start}},
			back:    scrMain,
		}
		m.screen = scrConfirm
	case "switch":
		m.screen = scrProfiles
		return loadProfiles
	case "quit":
		return tea.Quit
	}
	return nil
}

// startRemove runs from the confirmation box. The screen changes when the
// removal finishes, so the spinner stays up meanwhile.
func (m *model) startRemove() tea.Cmd {
	m.busy = "Removing the profile…"
	return tea.Batch(m.spin.Tick, removeProfileCmd(m.profile))
}

// openSyncList shows the sync list in the editor. back is the screen to
// return to when the editor closes.
func (m *model) openSyncList(back screen) tea.Cmd {
	data, err := os.ReadFile(m.profile.SyncListFile())
	if err != nil && !os.IsNotExist(err) {
		m.setFlash(err.Error(), true)
		return nil
	}
	m.taOrig = string(data)
	m.taWarned = false
	m.ta.SetValue(m.taOrig)
	m.syncBack = back
	m.screen = scrSyncList
	return m.ta.Focus()
}

func (m *model) openTask(kind, title string, fn taskFunc) tea.Cmd {
	m.task = startTask(fn)
	m.taskKind, m.taskTitle = kind, title
	m.taskLines = nil
	m.taskRunning, m.taskCancelled, m.taskErr = true, false, nil
	m.plan, m.showRaw = plan{}, false
	m.screen = scrTask
	m.renderTask()
	m.vp.GotoTop()
	return tea.Batch(m.spin.Tick, waitTask(m.task))
}

func (m *model) saveOption(opt option, val string) {
	old := m.cfg[opt.key]
	if val == old {
		return
	}
	if err := setConfig(m.profile.ConfigFile(), opt.key, val); err != nil {
		m.setFlash(err.Error(), true)
		return
	}
	m.reloadConfig()
	text := opt.key + " saved."
	if val == "" {
		text = opt.key + " reset to its default."
	}
	if opt.resync {
		m.needsResync = true
		text += " Run “Full resync” from the main menu for this to take effect."
	} else if m.mon.running {
		text += " Restart the background monitor for this to take effect."
	}
	m.setFlash(text, false)
}

func (m *model) saveSyncList() {
	path := m.profile.SyncListFile()
	content := strings.TrimRight(m.ta.Value(), "\n \t")
	var err error
	if strings.TrimSpace(content) == "" {
		// No rules means "sync everything", which the client expresses by
		// the file not existing.
		content = ""
		if err = os.Remove(path); os.IsNotExist(err) {
			err = nil
		}
	} else {
		content += "\n"
		err = writeFileAtomic(path, content)
	}
	if err != nil {
		m.setFlash(err.Error(), true)
		return
	}
	changed := content != m.taOrig
	m.taOrig = content
	m.ta.SetValue(content)
	m.screen = m.syncBack
	if changed {
		m.needsResync = true
		m.setFlash("Sync list saved. Run “Full resync” for it to take effect.", false)
	} else {
		m.setFlash("Sync list unchanged.", false)
	}
}

func (m *model) setFlash(text string, isErr bool) { m.flash, m.flashErr = text, isErr }

// ---- layout ----------------------------------------------------------------

func (m *model) contentWidth() int { return max(min(m.width-4, 100), 20) }
func (m *model) bodyHeight() int   { return max(m.height-5, 5) }

func (m *model) resize() {
	w, h := m.contentWidth(), m.bodyHeight()
	m.vp.Width, m.vp.Height = w, max(h-2, 1)
	m.ta.SetWidth(w)
	m.ta.SetHeight(max(h-7, 3))
	m.input.Width = w - 4
	if m.screen == scrTask {
		m.renderTask()
	}
}

// previewReady reports whether a resync preview finished and awaits a decision.
func (m *model) previewReady() bool {
	return m.screen == scrTask && m.taskKind == "preview" && !m.taskRunning && !m.taskCancelled && m.taskErr == nil
}

func (m *model) renderTask() {
	if m.previewReady() && !m.showRaw {
		m.vp.SetContent(lipgloss.NewStyle().Width(m.contentWidth()).Render(m.plan.render()))
		return
	}
	m.vp.SetContent(lipgloss.NewStyle().Width(m.contentWidth()).Render(strings.Join(m.taskLines, "\n")))
}
