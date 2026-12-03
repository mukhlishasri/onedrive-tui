package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

var (
	accent = lipgloss.AdaptiveColor{Light: "#0F6CBD", Dark: "#4DA3FF"}
	muted  = lipgloss.AdaptiveColor{Light: "#6B7280", Dark: "#8B93A1"}
	good   = lipgloss.AdaptiveColor{Light: "#15803D", Dark: "#4ADE80"}
	bad    = lipgloss.AdaptiveColor{Light: "#B91C1C", Dark: "#F87171"}
	warn   = lipgloss.AdaptiveColor{Light: "#B45309", Dark: "#FBBF24"}

	badgeStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(lipgloss.Color("#0F6CBD")).Padding(0, 1)
	boldStyle    = lipgloss.NewStyle().Bold(true)
	mutedStyle   = lipgloss.NewStyle().Foreground(muted)
	accentStyle  = lipgloss.NewStyle().Foreground(accent).Bold(true)
	goodStyle    = lipgloss.NewStyle().Foreground(good)
	badStyle     = lipgloss.NewStyle().Foreground(bad)
	warnStyle    = lipgloss.NewStyle().Foreground(warn)
	buttonStyle  = lipgloss.NewStyle().Padding(0, 2).Foreground(muted)
	buttonActive = lipgloss.NewStyle().Padding(0, 2).Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(lipgloss.Color("#0F6CBD"))
)

func (m *model) View() string {
	if m.width == 0 {
		return ""
	}
	var crumb, help string
	var body []string

	switch m.screen {
	case scrProfiles:
		crumb, body, help = "Profiles", m.profilesBody(), "↑/↓ move · enter open · n new profile · q quit"
	case scrNewProfile:
		crumb, help = "Profiles › New", "enter create · esc cancel"
		body = []string{
			boldStyle.Render("New profile"),
			"",
			"Each profile is a separate OneDrive account with its own settings.",
			"Give it a short name using letters, numbers, - or _.",
			"",
			m.input.View(),
		}
	case scrMain:
		crumb, body, help = m.profile.Name, m.mainBody(), "↑/↓ move · enter select · esc profiles · q quit"
	case scrConfig:
		crumb, body = m.profile.Name+" › Settings", m.configBody()
		help = "↑/↓ move · enter change · d reset to default · esc back"
	case scrConfigEdit:
		crumb, help = m.profile.Name+" › Settings › "+m.editing.label, "enter save · esc cancel"
		body = []string{
			boldStyle.Render(m.editing.label),
			"",
			m.editing.help,
			mutedStyle.Render("Leave empty to use the default (" + orNone(m.editing.def) + ")."),
			"",
			m.input.View(),
		}
	case scrSyncList:
		crumb, help = m.profile.Name+" › Settings › Choose what to sync", "ctrl+s save · esc back"
		body = []string{
			boldStyle.Render("Folders to sync") + mutedStyle.Render("  "+tilde(m.profile.SyncListFile())),
			"One folder or file per line, starting at the top of your OneDrive. Leave it empty to sync everything.",
			mutedStyle.Render("  /Documents          sync this folder"),
			mutedStyle.Render("  /Notes/todo.txt     sync this file"),
			mutedStyle.Render("  !/Documents/Temp    leave this part out (put these lines first)"),
			"",
		}
		body = append(body, strings.Split(m.ta.View(), "\n")...)
	case scrFolderPrompt:
		crumb, help = m.profile.Name+" › Sync one folder", "enter sync · esc cancel"
		body = []string{boldStyle.Render("Folder to sync once"), ""}
		body = append(body, wrapLines("Give a folder inside your sync folder, relative to it. Only this folder is synced, once. "+
			"Use it to get one folder up to date without a full sync.", m.contentWidth())...)
		body = append(body, "", m.input.View())
	case scrTask:
		crumb, body, help = m.profile.Name+" › "+m.taskTitle, m.taskBody(), m.taskHelp()
	case scrConfirm:
		crumb, body, help = m.profile.Name, m.confirmBody(), "←/→ choose · enter confirm · esc cancel"
	}

	h := m.bodyHeight()
	if len(body) > h {
		body = body[:h]
	}
	for len(body) < h {
		body = append(body, "")
	}

	status := ""
	switch {
	case m.busy != "":
		status = m.spin.View() + " " + m.busy
	case m.flash != "" && m.flashErr:
		status = badStyle.Render("✗ " + m.flash)
	case m.flash != "":
		status = goodStyle.Render(m.flash)
	}

	lines := []string{badgeStyle.Render("OneDrive") + "  " + mutedStyle.Render(crumb), ""}
	lines = append(lines, body...)
	lines = append(lines, "", status, mutedStyle.Render(help))

	clip := lipgloss.NewStyle().MaxWidth(m.width)
	for i, l := range lines {
		lines[i] = clip.Render("  " + l)
	}
	return strings.Join(lines, "\n")
}

func (m *model) profilesBody() []string {
	lines := []string{boldStyle.Render("Which OneDrive account do you want to manage?"), ""}
	if m.rows == nil {
		return append(lines, mutedStyle.Render("Looking for profiles…"))
	}
	for i, r := range m.rows {
		state := mutedStyle.Render("○ not signed in")
		switch {
		case r.mon.running:
			state = goodStyle.Render("● syncing in background")
		case r.signedIn:
			state = mutedStyle.Render("● signed in, monitor off")
		}
		lines = append(lines, cursorLine(i == m.rowCursor, pad(r.Name, 22), state+mutedStyle.Render("   "+tilde(r.Dir))))
	}
	lines = append(lines, "", cursorLine(m.rowCursor == len(m.rows), "+ New profile", ""))
	return lines
}

func (m *model) mainBody() []string {
	account := warnStyle.Render("○ Not signed in")
	if m.signedIn {
		account = goodStyle.Render("● Signed in")
	}
	monitor := mutedStyle.Render("○ Off")
	if m.mon.running {
		monitor = goodStyle.Render("● Running") + mutedStyle.Render(" ("+m.mon.how+")")
	}
	folder := m.cfg["sync_dir"]
	if folder == "" {
		folder = "~/OneDrive"
	}
	label := func(s string) string { return mutedStyle.Render(pad(s, 9)) }
	head := []string{
		label("Account") + account,
		label("Monitor") + monitor,
		label("Folder") + folder,
	}
	if m.needsResync {
		head = append(head, warnStyle.Render("! Some changes need a “Full resync” before they take effect."))
	}
	head = append(head, "")

	var list []string
	cur := 0
	for i, it := range m.menu() {
		if it.id == "" {
			if i > 0 {
				list = append(list, "")
			}
			list = append(list, mutedStyle.Render(strings.ToUpper(it.label)))
			continue
		}
		if i == m.menuCursor {
			cur = len(list)
		}
		list = append(list, cursorLine(i == m.menuCursor, pad(it.label, 28), mutedStyle.Render(it.desc)))
	}
	return append(head, window(list, cur, m.bodyHeight()-len(head))...)
}

func (m *model) configBody() []string {
	var list []string
	cur := 0
	for i, o := range options {
		if o.group != "" {
			if len(list) > 0 {
				list = append(list, "")
			}
			list = append(list, mutedStyle.Render(strings.ToUpper(o.group)))
			if o.group == "Folders" {
				list = append(list, m.folderTable()...)
				list = append(list, "")
			}
		}
		if i == m.cfgCursor {
			cur = len(list)
		}
		list = append(list, cursorLine(i == m.cfgCursor, pad(o.label, 44), m.optionValue(o)))
	}
	o := options[m.cfgCursor]
	foot := append([]string{""}, wrapLines(o.help, m.contentWidth())...)
	if o.kind == kindSyncList {
		foot = append(foot, mutedStyle.Render("Stored in the sync_list file of this profile."))
	} else {
		foot = append(foot, mutedStyle.Render("abraunegg/onedrive setting: "+o.key))
	}
	if o.resync {
		foot = append(foot, warnStyle.Render("Changing this needs a full resync afterwards."))
	}
	return append(window(list, cur, m.bodyHeight()-len(foot)), foot...)
}

// optionValue is how a setting's current value is shown.
func (m *model) optionValue(o option) string {
	if o.kind == kindSyncList {
		switch n := syncListCount(m.profile); n {
		case 0:
			return mutedStyle.Render("everything")
		case 1:
			return "1 item"
		default:
			return fmt.Sprintf("%d items", n)
		}
	}
	val, set := m.cfg[o.key]
	if o.kind == kindBool {
		on := val == "true"
		if !set {
			on = o.def == "true"
			return mutedStyle.Render(map[bool]string{true: "on", false: "off"}[on] + "  (default)")
		}
		return map[bool]string{true: goodStyle.Render("on"), false: "off"}[on]
	}
	if !set || val == "" {
		return mutedStyle.Render(orNone(o.def) + "  (default)")
	}
	return val
}

// syncListItems returns the non-empty lines of the profile's sync list.
func syncListItems(p Profile) []string {
	data, _ := os.ReadFile(p.SyncListFile())
	var items []string
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			items = append(items, line)
		}
	}
	return items
}

func syncListCount(p Profile) int { return len(syncListItems(p)) }

// folderTable shows where each sync list item lives: on this computer, as
// the item name, and in OneDrive.
func (m *model) folderTable() []string {
	dir := m.cfg["sync_dir"]
	if dir == "" {
		dir = "~/OneDrive"
	}
	const colLocal, colItem = 36, 28
	header := pad("LOCAL SYNC DIR", colLocal) + pad("SYNC ITEM", colItem) + "DIRECTORY IN ONEDRIVE"
	lines := []string{mutedStyle.Render(header)}
	items := syncListItems(m.profile)
	if len(items) == 0 {
		return append(lines, pad(dir, colLocal)+pad("everything", colItem)+"/ (the whole OneDrive)")
	}
	for _, item := range items {
		if strings.HasPrefix(item, "!") {
			lines = append(lines, pad("(left out)", colLocal)+pad(item, colItem)+mutedStyle.Render("not synced"))
			continue
		}
		local := strings.TrimRight(dir, "/") + "/" + strings.TrimLeft(item, "/")
		lines = append(lines, pad(local, colLocal)+pad(item, colItem)+item)
	}
	return lines
}

func (m *model) taskBody() []string {
	var status string
	switch {
	case m.taskRunning && m.taskCancelled:
		status = m.spin.View() + " Cancelling…"
	case m.taskRunning && m.taskKind == "logs":
		status = m.spin.View() + " Following the log"
	case m.taskRunning && m.taskKind == "preview":
		status = m.spin.View() + " Checking what a resync would change. Nothing is being changed yet…"
	case m.previewReady() && m.showRaw:
		status = accentStyle.Render("Trial run output") + mutedStyle.Render("  ·  press y to start the resync, esc to cancel")
	case m.previewReady():
		status = accentStyle.Render(planHeadline(m.plan.total())) + mutedStyle.Render("  ·  press y to start it, esc to cancel")
	case m.taskRunning:
		status = m.spin.View() + " Working…"
	case m.taskCancelled:
		status = warnStyle.Render("■ Cancelled")
	case m.taskErr != nil:
		status = badStyle.Render("✗ Failed: " + m.taskErr.Error())
	default:
		status = goodStyle.Render("✓ Done")
	}
	out := []string{status, ""}
	if len(m.taskLines) == 0 && m.taskRunning {
		return append(out, mutedStyle.Render("Waiting for output…"))
	}
	return append(out, strings.Split(m.vp.View(), "\n")...)
}

func (m *model) taskHelp() string {
	switch {
	case m.taskRunning && m.taskKind == "logs":
		return "↑/↓ scroll · esc back"
	case m.taskRunning:
		return "↑/↓ scroll · x cancel"
	case m.previewReady() && m.showRaw:
		return "↑/↓ scroll · tab summary · y start the resync · esc cancel"
	case m.previewReady():
		return "↑/↓ scroll · tab full output · y start the resync · esc cancel"
	}
	return "↑/↓ scroll · esc back"
}

func (m *model) confirmBody() []string {
	c := m.confirm
	out := []string{boldStyle.Render(c.title), ""}
	wrapped := lipgloss.NewStyle().Width(min(m.contentWidth(), 72)).Render(c.body)
	out = append(out, strings.Split(wrapped, "\n")...)
	labels := []string{"Cancel"}
	for _, ch := range c.choices {
		labels = append(labels, ch.label)
	}
	row := ""
	for i, l := range labels {
		st := buttonStyle
		if i == c.cursor {
			st = buttonActive
		}
		row += st.Render(l) + " "
	}
	return append(out, "", row)
}

// ---- small helpers ---------------------------------------------------------

func cursorLine(selected bool, label, rest string) string {
	if selected {
		return accentStyle.Render("❯ "+label) + " " + rest
	}
	return "  " + label + " " + rest
}

func pad(s string, n int) string {
	if w := lipgloss.Width(s); w < n {
		return s + strings.Repeat(" ", n-w)
	}
	return s
}

// window returns at most h of the lines, scrolled so that line cur is visible.
func window(lines []string, cur, h int) []string {
	if h < 1 {
		h = 1
	}
	if len(lines) <= h {
		return lines
	}
	start := min(max(cur-h/2, 0), len(lines)-h)
	return lines[start : start+h]
}

func tilde(path string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(path, home+"/") {
		return "~" + strings.TrimPrefix(path, home)
	}
	return path
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

func planHeadline(n int) string {
	switch n {
	case 0:
		return "A full resync will not transfer anything"
	case 1:
		return "A full resync will make 1 change"
	}
	return fmt.Sprintf("A full resync will make %d changes", n)
}

// wrapLines wraps text to width and returns it as separate lines.
func wrapLines(text string, width int) []string {
	return strings.Split(lipgloss.NewStyle().Width(width).Render(text), "\n")
}
