package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type optKind int

const (
	kindText optKind = iota
	kindInt
	kindBool
	kindSyncList // opens the sync list editor instead of changing a value
)

// option describes one row of the settings screen. key is the client's own
// config key, so the file stays readable by the client.
type option struct {
	key, label, help string
	def              string // the client's built-in default, shown when the key is unset
	kind             optKind
	resync           bool   // changing it requires a full resync
	group            string // heading shown above the first row of a group
}

var options = []option{
	{key: "sync_dir", group: "Folders", label: "Folder on this computer",
		help: "The folder on this computer that holds your OneDrive files. It is created if it does not exist.",
		def:  "~/OneDrive", kind: kindText, resync: true},
	{key: "sync_list", label: "Choose what to sync",
		help: "Pick the OneDrive folders to sync, one per line. Leave it empty to sync everything. Opens an editor.",
		kind: kindSyncList, resync: true},

	{key: "download_only", group: "Direction", label: "Only download (never upload)",
		help: "Copies OneDrive to this computer and never sends changes back to OneDrive.",
		def:  "false", kind: kindBool},
	{key: "upload_only", label: "Only upload (never download)",
		help: "Sends this computer's changes to OneDrive and never brings changes down from it.",
		def:  "false", kind: kindBool},
	{key: "local_first", label: "This computer's changes go first",
		help: "Uploads this computer's changes before downloading OneDrive's. When both sides changed a file, this computer's version is the one that wins.",
		def:  "false", kind: kindBool},

	{key: "skip_file", group: "Skipping", label: "Skip files with these names",
		help: "Names that are never synced, separated by |. * matches any text, so *.tmp skips every file ending in .tmp. The default skips temporary and partly downloaded files.",
		def:  "~*|.~*|*.tmp|*.swp|*.partial", kind: kindText, resync: true},
	{key: "skip_dir", label: "Skip folders with these names",
		help: "Folder names that are never synced, separated by |, for example node_modules|.git. They are skipped wherever they appear.",
		def:  "", kind: kindText, resync: true},
	{key: "skip_dotfiles", label: "Skip names that start with a dot",
		help: "Skips hidden files and folders, such as .git or .env.",
		def:  "false", kind: kindBool, resync: true},
	{key: "skip_symlinks", label: "Skip symbolic links",
		help: "Links to other files or folders are not synced.",
		def:  "false", kind: kindBool, resync: true},
	{key: "check_nosync", label: "Skip folders that contain a .nosync file",
		help: "A folder with a file named .nosync in it is skipped, together with everything inside it.",
		def:  "false", kind: kindBool, resync: true},
	{key: "check_nomount", label: "Stop if the folder holds a .nosync file",
		help: "Stops the whole sync when the top of the sync folder has a .nosync file. Use it as a safety switch for a drive that may not be mounted.",
		def:  "false", kind: kindBool},
	{key: "skip_size", label: "Skip files larger than (MB)",
		help: "Larger new files are not synced. 0 means no limit.",
		def:  "0", kind: kindInt},

	{key: "monitor_interval", group: "Automatic sync", label: "Automatic sync every (seconds)",
		help: "How long the background monitor waits between syncs.",
		def:  "300", kind: kindInt},
	{key: "monitor_fullscan_frequency", label: "Full check every (cycles)",
		help: "Number of monitor cycles between full checks of the whole OneDrive. Full checks catch changes the monitor may have missed.",
		def:  "12", kind: kindInt},
	{key: "monitor_log_frequency", label: "Status line in the log every (cycles)",
		help: "How often the monitor writes a status line to its log.",
		def:  "12", kind: kindInt},
	{key: "disable_notifications", label: "Turn off desktop notifications",
		help: "Stops the pop-up messages the monitor shows when files change.",
		def:  "false", kind: kindBool},

	{key: "threads", group: "Speed", label: "Files transferred at the same time",
		help: "More is faster on a good connection. Keep it at or below the number of CPU cores.",
		def:  "8", kind: kindInt},
}

var configLine = regexp.MustCompile(`^\s*([A-Za-z_]+)\s*=\s*"(.*)"\s*$`)

// readConfig returns the key/value pairs set in an onedrive config file.
// A key that appears several times (allowed for skip_file and skip_dir) is
// joined with "|", which is how the client itself combines them.
func readConfig(path string) (map[string]string, error) {
	vals := map[string]string{}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return vals, nil
	}
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		m := configLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if old, ok := vals[m[1]]; ok && old != "" {
			vals[m[1]] = old + "|" + m[2]
		} else {
			vals[m[1]] = m[2]
		}
	}
	return vals, nil
}

// setConfig sets key to val in the config file, or removes the key when val is
// empty so the client falls back to its default. Other lines are left as is.
func setConfig(path, key, val string) error {
	var lines []string
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if len(data) > 0 {
		lines = strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	}

	newLine := key + ` = "` + val + `"`
	out := make([]string, 0, len(lines)+1)
	done := false
	for _, line := range lines {
		m := configLine.FindStringSubmatch(line)
		if m == nil || m[1] != key {
			out = append(out, line)
			continue
		}
		if val != "" && !done {
			out = append(out, newLine)
		}
		done = true
	}
	if val != "" && !done {
		out = append(out, newLine)
	}

	content := ""
	if len(out) > 0 {
		content = strings.Join(out, "\n") + "\n"
	}
	return writeFileAtomic(path, content)
}

// writeFileAtomic replaces path in one step so a crash cannot leave a
// half-written file. It keeps the existing file's permissions.
func writeFileAtomic(path, content string) error {
	mode := os.FileMode(0o600)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".onedrive-tui-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
