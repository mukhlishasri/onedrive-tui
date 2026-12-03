package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRemoveProfileKeepsSyncFolder(t *testing.T) {
	t.Setenv("ONEDRIVE_TUI_NO_SYSTEMD", "1")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	p := profileFor(configBase(), "work")
	if err := os.MkdirAll(p.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	synced := t.TempDir() // stands in for the user's OneDrive folder
	if err := os.WriteFile(filepath.Join(synced, "keep.txt"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(p.ConfigFile(), "sync_dir = \""+synced+"\"\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(p.LogFile(), "log"); err != nil {
		t.Fatal(err)
	}

	if err := removeProfile(p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.Dir); !os.IsNotExist(err) {
		t.Fatalf("profile directory should be gone: %v", err)
	}
	if _, err := os.Stat(filepath.Join(synced, "keep.txt")); err != nil {
		t.Fatalf("the sync folder was touched: %v", err)
	}
}

func TestRemoveProfileRefusesSyncFolderInsideProfile(t *testing.T) {
	t.Setenv("ONEDRIVE_TUI_NO_SYSTEMD", "1")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p := profileFor(configBase(), "work")
	inside := filepath.Join(p.Dir, "files")
	if err := os.MkdirAll(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(p.ConfigFile(), "sync_dir = \""+inside+"\"\n"); err != nil {
		t.Fatal(err)
	}
	if err := removeProfile(p); err == nil {
		t.Fatal("removal should refuse when the sync folder is inside the profile")
	}
	if _, err := os.Stat(inside); err != nil {
		t.Fatalf("nothing should have been deleted: %v", err)
	}
}
