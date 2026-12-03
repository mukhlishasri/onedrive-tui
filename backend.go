package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Profile is one OneDrive account: a config directory used with --confdir.
type Profile struct {
	Name string // "default" or the suffix of ~/.config/onedrive-<name>
	Dir  string
}

func (p Profile) IsDefault() bool { return p.Name == "default" }

// Service is the systemd user unit that runs the monitor for this profile.
func (p Profile) Service() string {
	if p.IsDefault() {
		return "onedrive"
	}
	return "onedrive@" + p.Name
}

// SignedIn reports whether the client has stored a login for this profile.
func (p Profile) SignedIn() bool {
	st, err := os.Stat(filepath.Join(p.Dir, "refresh_token"))
	return err == nil && st.Size() > 0
}

func (p Profile) ConfigFile() string   { return filepath.Join(p.Dir, "config") }
func (p Profile) SyncListFile() string { return filepath.Join(p.Dir, "sync_list") }

// LogFile receives the output of a monitor started without systemd.
func (p Profile) LogFile() string {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "onedrive-tui", p.Name+".log")
}

func configBase() string {
	if dir, err := os.UserConfigDir(); err == nil {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config")
}

func profileFor(base, name string) Profile {
	if name == "default" {
		return Profile{Name: name, Dir: filepath.Join(base, "onedrive")}
	}
	return Profile{Name: name, Dir: filepath.Join(base, "onedrive-"+name)}
}

// sanitizeName keeps only characters that are safe in a directory and unit name.
func sanitizeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// listProfiles finds ~/.config/onedrive and ~/.config/onedrive-*.
func listProfiles() []Profile {
	base := configBase()
	var out []Profile
	entries, _ := os.ReadDir(base)
	for _, e := range entries {
		name := e.Name()
		if st, err := os.Stat(filepath.Join(base, name)); err != nil || !st.IsDir() {
			continue
		}
		switch {
		case name == "onedrive":
			out = append(out, profileFor(base, "default"))
		case strings.HasPrefix(name, "onedrive-") && len(name) > len("onedrive-"):
			out = append(out, profileFor(base, strings.TrimPrefix(name, "onedrive-")))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDefault() != out[j].IsDefault() {
			return out[i].IsDefault()
		}
		return out[i].Name < out[j].Name
	})
	if len(out) == 0 {
		out = append(out, profileFor(base, "default"))
	}
	return out
}

// ---- background monitor ----------------------------------------------------

type monState struct {
	running bool
	how     string // "systemd" or "standalone"
}

func runQuiet(timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func systemdActive(p Profile) bool {
	if noSystemd() {
		return false
	}
	out, _ := runQuiet(5*time.Second, "systemctl", "--user", "is-active", p.Service())
	// "activating" covers the unit's 15 second start-up delay.
	return out == "active" || out == "activating" || out == "reloading"
}

// monitorPIDs finds "onedrive --monitor" processes that belong to the profile.
func monitorPIDs(p Profile) []int {
	var pids []int
	entries, _ := os.ReadDir("/proc")
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil || len(raw) == 0 {
			continue
		}
		args := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
		if filepath.Base(args[0]) != "onedrive" {
			continue
		}
		monitor, confdir := false, ""
		for i := 1; i < len(args); i++ {
			switch a := args[i]; {
			case a == "--monitor" || a == "-m":
				monitor = true
			case a == "--confdir" && i+1 < len(args):
				confdir = args[i+1]
				i++
			case strings.HasPrefix(a, "--confdir="):
				confdir = strings.TrimPrefix(a, "--confdir=")
			}
		}
		if !monitor {
			continue
		}
		if confdir == "" && p.IsDefault() || confdir != "" && filepath.Clean(confdir) == filepath.Clean(p.Dir) {
			pids = append(pids, pid)
		}
	}
	return pids
}

func monitorState(p Profile) monState {
	if systemdActive(p) {
		return monState{true, "systemd"}
	}
	if len(monitorPIDs(p)) > 0 {
		return monState{true, "standalone"}
	}
	return monState{}
}

// startMonitor starts continuous syncing. It prefers the systemd user service
// and falls back to a detached process that keeps running after the TUI exits.
func startMonitor(p Profile) (string, error) {
	if st := monitorState(p); st.running {
		return st.how, nil
	}
	if !noSystemd() {
		if _, err := runQuiet(2*time.Minute, "systemctl", "--user", "start", p.Service()); err == nil && systemdActive(p) {
			return "systemd", nil
		}
	}

	logPath := p.LogFile()
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		return "", err
	}
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return "", err
	}
	defer logf.Close()
	fmt.Fprintf(logf, "\n--- monitor started by onedrive-tui at %s ---\n", time.Now().Format("2006-01-02 15:04:05"))

	cmd := exec.Command("onedrive", "--confdir", p.Dir, "--monitor")
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // survive the TUI and its terminal
	if err := cmd.Start(); err != nil {
		return "", err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	select {
	case <-exited:
		return "", fmt.Errorf("monitor exited straight away: %s", lastLine(logPath))
	case <-time.After(2 * time.Second):
		return "standalone", nil
	}
}

// stopMonitor stops the monitor however it was started and waits for it to exit.
func stopMonitor(p Profile) error {
	if systemdActive(p) {
		if out, err := runQuiet(2*time.Minute, "systemctl", "--user", "stop", p.Service()); err != nil {
			return fmt.Errorf("systemctl stop: %s", out)
		}
	}
	for _, pid := range monitorPIDs(p) {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	}
	deadline := time.Now().Add(30 * time.Second)
	for len(monitorPIDs(p)) > 0 {
		if time.Now().After(deadline) {
			return errors.New("the monitor did not stop within 30 seconds")
		}
		time.Sleep(200 * time.Millisecond)
	}
	return nil
}

// removeProfile forgets a profile: its login, settings, sync list and sync
// database, which live in the client's config directory, and its log. The
// folder on this computer and the files in OneDrive are not touched.
func removeProfile(p Profile) error {
	if err := stopMonitor(p); err != nil {
		return err
	}
	if !noSystemd() {
		// Stops the unit starting again at login; harmless if it was never enabled.
		_, _ = runQuiet(time.Minute, "systemctl", "--user", "disable", p.Service())
	}
	// Refuse if the sync folder sits inside the profile's config directory,
	// so that removing the directory can never remove synced files.
	cfg, _ := readConfig(p.ConfigFile())
	syncDir := cfg["sync_dir"]
	if syncDir == "" {
		syncDir = "~/OneDrive"
	}
	if rel, err := filepath.Rel(filepath.Clean(p.Dir), filepath.Clean(expandHome(syncDir))); err == nil && !strings.HasPrefix(rel, "..") {
		return fmt.Errorf("the folder %s is inside the profile's settings folder, so the profile cannot be removed safely", syncDir)
	}
	if err := os.RemoveAll(p.Dir); err != nil {
		return err
	}
	_ = os.Remove(p.LogFile())
	return nil
}

// expandHome replaces a leading ~ with the home directory.
func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~"))
		}
	}
	return path
}

func noSystemd() bool { return os.Getenv("ONEDRIVE_TUI_NO_SYSTEMD") != "" }

func lastLine(path string) string {
	data, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	return lines[len(lines)-1]
}

// ---- tasks: long-running work whose output is streamed to the screen -------

type taskEvent struct {
	line string
	done bool
	err  error
}

type taskFunc func(ctx context.Context, emit func(string)) error

type task struct {
	id        int
	ch        chan taskEvent
	cancel    context.CancelFunc
	abandoned chan struct{} // closed when the UI stops listening
}

var taskSeq int

func startTask(fn taskFunc) *task {
	ctx, cancel := context.WithCancel(context.Background())
	taskSeq++
	t := &task{id: taskSeq, ch: make(chan taskEvent, 256), cancel: cancel, abandoned: make(chan struct{})}
	send := func(ev taskEvent) {
		select {
		case t.ch <- ev:
		case <-t.abandoned:
		}
	}
	go func() {
		err := fn(ctx, func(line string) { send(taskEvent{line: line}) })
		send(taskEvent{done: true, err: err})
		cancel()
	}()
	return t
}

// abandon cancels the task and lets its goroutine finish without a listener.
func (t *task) abandon() {
	t.cancel()
	close(t.abandoned)
}

// runStream runs a command and emits its output line by line. Cancelling ctx
// interrupts the command the same way Ctrl+C would.
func runStream(ctx context.Context, emit func(string), name string, args ...string) error {
	pr, pw, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = pw, pw
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 15 * time.Second
	if err := cmd.Start(); err != nil {
		pw.Close()
		pr.Close()
		return err
	}
	pw.Close()

	sc := bufio.NewScanner(pr)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	sc.Split(splitLines)
	for sc.Scan() {
		emit(strings.ReplaceAll(sc.Text(), "\t", "    "))
	}
	pr.Close()
	return cmd.Wait()
}

// splitLines is bufio.ScanLines that also breaks on a bare carriage return,
// which the client uses to redraw progress lines.
func splitLines(data []byte, atEOF bool) (int, []byte, error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		adv := i + 1
		if data[i] == '\r' {
			if adv == len(data) && !atEOF {
				return 0, nil, nil // wait to see whether a \n follows
			}
			if adv < len(data) && data[adv] == '\n' {
				adv++
			}
		}
		return adv, data[:i], nil
	}
	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}

func commandTask(name string, args ...string) taskFunc {
	return func(ctx context.Context, emit func(string)) error {
		return runStream(ctx, emit, name, args...)
	}
}

// syncTask runs a one-off sync. A running monitor holds the client's database,
// so it is paused first and started again afterwards, even if the sync fails
// or is cancelled.
func syncTask(p Profile, resync bool) taskFunc {
	args := []string{"--confdir", p.Dir, "--sync"}
	if resync {
		// --resync-auth answers the client's own "are you sure" prompt;
		// the TUI has already asked.
		args = append(args, "--resync", "--resync-auth")
	}
	return pausedTask(p, args)
}

// singleFolderTask syncs one folder, given relative to the sync folder.
func singleFolderTask(p Profile, folder string) taskFunc {
	return pausedTask(p, []string{"--confdir", p.Dir, "--sync", "--single-directory", folder})
}

// logoutTask removes the saved login. The monitor is stopped first, since it
// cannot run without a login.
func logoutTask(p Profile) taskFunc {
	return func(ctx context.Context, emit func(string)) error {
		if monitorState(p).running {
			emit("Stopping the background monitor first…")
			if err := stopMonitor(p); err != nil {
				return err
			}
		}
		return runStream(ctx, emit, "onedrive", "--confdir", p.Dir, "--logout")
	}
}

// pausedTask runs the client with args. A running monitor holds the client's
// database, so it is paused first and started again afterwards, even if the
// run fails or is cancelled.
func pausedTask(p Profile, args []string) taskFunc {
	return func(ctx context.Context, emit func(string)) error {
		paused := false
		if monitorState(p).running {
			emit("Pausing the background monitor so it does not conflict…")
			if err := stopMonitor(p); err != nil {
				return err
			}
			paused = true
		}

		err := runStream(ctx, emit, "onedrive", args...)

		if paused {
			emit("")
			emit("Starting the background monitor again…")
			if _, merr := startMonitor(p); merr != nil {
				emit("Could not restart the monitor: " + merr.Error())
				if err == nil {
					err = merr
				}
			}
		}
		return err
	}
}

func monitorDetailsTask(p Profile) taskFunc {
	return func(ctx context.Context, emit func(string)) error {
		st := monitorState(p)
		switch {
		case !st.running:
			emit("The background monitor is not running.")
		case st.how == "systemd":
			emit("The background monitor is running as the systemd user service " + p.Service() + ".")
		default:
			emit("The background monitor is running as a standalone process.")
			emit("Its output is written to " + p.LogFile())
		}
		if pids := monitorPIDs(p); len(pids) > 0 {
			emit("")
			for _, pid := range pids {
				emit("Process ID: " + strconv.Itoa(pid))
			}
		}
		if _, err := exec.LookPath("systemctl"); err == nil && (p.IsDefault() || st.how == "systemd") {
			emit("")
			emit("systemctl --user status " + p.Service())
			emit("")
			// A non-zero exit only means the unit is inactive.
			_ = runStream(ctx, emit, "systemctl", "--user", "status", p.Service(), "--no-pager", "--full")
		}
		return nil
	}
}

// logsTask follows the monitor's log until cancelled.
func logsTask(p Profile) taskFunc {
	return func(ctx context.Context, emit func(string)) error {
		_, statErr := os.Stat(p.LogFile())
		if !systemdActive(p) && statErr == nil {
			return runStream(ctx, emit, "tail", "-n", "200", "-F", p.LogFile())
		}
		if !p.IsDefault() && statErr != nil {
			emit("No logs yet. Start the background monitor first.")
			return nil
		}
		return runStream(ctx, emit, "journalctl", "--user-unit", p.Service(), "-n", "200", "-f", "--no-pager")
	}
}
