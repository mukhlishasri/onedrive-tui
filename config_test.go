package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSetConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	start := "# my settings\nsync_dir = \"~/OneDrive/\"\nskip_file = \"*.tmp\"\nskip_file = \"*.bak\"\n"
	if err := os.WriteFile(path, []byte(start), 0o644); err != nil {
		t.Fatal(err)
	}

	vals, err := readConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if vals["sync_dir"] != "~/OneDrive/" || vals["skip_file"] != "*.tmp|*.bak" {
		t.Fatalf("unexpected values: %v", vals)
	}

	steps := []struct{ key, val string }{
		{"sync_dir", "~/Cloud Files"}, // replace, value with a space
		{"skip_file", "*.tmp|*.bak"},  // collapse duplicates into one line
		{"threads", "4"},              // append a new key
	}
	for _, s := range steps {
		if err := setConfig(path, s.key, s.val); err != nil {
			t.Fatal(err)
		}
	}
	want := "# my settings\nsync_dir = \"~/Cloud Files\"\nskip_file = \"*.tmp|*.bak\"\nthreads = \"4\"\n"
	if got, _ := os.ReadFile(path); string(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}

	if err := setConfig(path, "skip_file", ""); err != nil { // remove
		t.Fatal(err)
	}
	want = "# my settings\nsync_dir = \"~/Cloud Files\"\nthreads = \"4\"\n"
	if got, _ := os.ReadFile(path); string(got) != want {
		t.Fatalf("after remove got:\n%s\nwant:\n%s", got, want)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o644 {
		t.Fatalf("file mode changed to %v", st.Mode().Perm())
	}
}

func TestSetConfigCreatesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config")
	if err := setConfig(path, "threads", "2"); err != nil {
		t.Fatal(err)
	}
	vals, err := readConfig(path)
	if err != nil || vals["threads"] != "2" {
		t.Fatalf("vals=%v err=%v", vals, err)
	}
}

func TestProfileNames(t *testing.T) {
	if got := sanitizeName(" work account!/.. "); got != "workaccount" {
		t.Fatalf("sanitizeName = %q", got)
	}
	p := profileFor("/cfg", "work")
	if p.Dir != "/cfg/onedrive-work" || p.Service() != "onedrive@work" {
		t.Fatalf("unexpected profile %+v / %s", p, p.Service())
	}
	d := profileFor("/cfg", "default")
	if d.Dir != "/cfg/onedrive" || d.Service() != "onedrive" {
		t.Fatalf("unexpected default profile %+v / %s", d, d.Service())
	}
}

func TestPlan(t *testing.T) {
	var p plan
	for _, line := range []string{
		"Downloading file: ./Documents/a.txt ... done",
		"Uploading new file: ./Photos/b.jpg ... done",
		"Uploading modified file: Notes/c.md ... done",
		"Successfully created the remote directory ./Photos/2026 on Microsoft OneDrive",
		"Trying to delete local file: old.txt",
		"Deleting local file: old.txt",
		"Deleting item from Microsoft OneDrive: ./gone.txt",
		"The local file to replace (./Documents/a.txt) has been modified locally since the last download. Renaming it to avoid potential local data loss.",
		"Sync with Microsoft OneDrive is complete",
	} {
		p.add(line)
	}
	got := [][]string{p.download, p.uploadNew, p.uploadChange, p.createOnline, p.deleteLocal, p.deleteOnline, p.backedUp}
	want := []string{"Documents/a.txt", "Photos/b.jpg", "Notes/c.md", "Photos/2026", "old.txt", "gone.txt", "Documents/a.txt"}
	for i, w := range want {
		if len(got[i]) != 1 || got[i][0] != w {
			t.Fatalf("group %d = %v, want [%s]", i, got[i], w)
		}
	}
	if p.total() != 7 {
		t.Fatalf("total = %d", p.total())
	}
}
