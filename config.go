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
)

// option describes one setting of the onedrive client that the TUI can edit.
type option struct {
	key    string
	help   string
	def    string // the client's built-in default, shown when the key is unset
	kind   optKind
	resync bool // changing it requires a full resync
}

var options = []option{
	{"sync_dir", "Local folder that is synchronised with OneDrive.", "~/OneDrive", kindText, true},
	{"skip_file", "File name patterns to skip, separated by | (e.g. ~*|*.tmp).", "~*|.~*|*.tmp|*.swp|*.partial", kindText, true},
	{"skip_dir", "Directory patterns to skip, separated by |.", "", kindText, true},
	{"skip_dotfiles", "Skip files and folders whose name starts with a dot.", "false", kindBool, true},
	{"skip_symlinks", "Skip symbolic links.", "false", kindBool, true},
	{"skip_size", "Skip new files larger than this size in MB (0 = no limit).", "0", kindInt, false},
	{"download_only", "Only download from OneDrive, never upload.", "false", kindBool, false},
	{"upload_only", "Only upload to OneDrive, never download.", "false", kindBool, false},
	{"local_first", "Treat local files as the source of truth when syncing.", "false", kindBool, false},
	{"monitor_interval", "Seconds between syncs while the background monitor is running.", "300", kindInt, false},
	{"monitor_log_frequency", "Log a status line every N monitor cycles.", "12", kindInt, false},
	{"monitor_fullscan_frequency", "Monitor cycles between full scans of OneDrive.", "12", kindInt, false},
	{"check_nomount", "Stop syncing if a .nosync file exists in the sync folder root.", "false", kindBool, false},
	{"check_nosync", "Skip any directory that contains a .nosync file.", "false", kindBool, false},
	{"disable_notifications", "Turn off desktop notifications in monitor mode.", "false", kindBool, false},
	{"threads", "Number of parallel transfer threads (keep at or below CPU cores).", "8", kindInt, false},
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
