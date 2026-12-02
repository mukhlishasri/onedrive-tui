// mkdeb builds onedrive-tui and packages it as a .deb in ./dist.
//
// Run it from the repository root:
//
//	go run ./tools/mkdeb -version 1.0.0
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const controlTemplate = `Package: onedrive-tui
Version: %s
Section: utils
Priority: optional
Architecture: %s
Maintainer: %s
Recommends: onedrive
Homepage: https://github.com/mukhlishasri/onedrive-tui
Description: Terminal interface for the abraunegg/onedrive client
 Menu-driven tool to sync, change settings, manage several OneDrive
 accounts and control the background monitor of the onedrive client
 without remembering command-line flags.
`

func main() {
	version := flag.String("version", "1.0.0", "package version")
	arch := flag.String("arch", runtime.GOARCH, "target architecture (amd64, arm64, ...)")
	maintainer := flag.String("maintainer", "", "maintainer field (default: your git user name)")
	flag.Parse()

	if err := build(*version, *arch, *maintainer); err != nil {
		fmt.Fprintln(os.Stderr, "mkdeb:", err)
		os.Exit(1)
	}
}

func build(version, arch, maintainer string) error {
	if _, err := os.Stat("go.mod"); err != nil {
		return fmt.Errorf("run this from the repository root")
	}
	if maintainer == "" {
		out, _ := exec.Command("git", "config", "user.name").Output()
		maintainer = strings.TrimSpace(string(out))
	}
	if maintainer == "" {
		maintainer = "onedrive-tui maintainers"
	}

	stage, err := os.MkdirTemp("", "onedrive-tui-deb-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	// dpkg-deb refuses a package root that is not world-readable.
	if err := os.Chmod(stage, 0o755); err != nil {
		return err
	}

	binDir := filepath.Join(stage, "usr", "bin")
	debDir := filepath.Join(stage, "DEBIAN")
	for _, d := range []string{binDir, debDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}

	gobuild := exec.Command("go", "build", "-trimpath",
		"-ldflags", "-s -w -X main.version="+version,
		"-o", filepath.Join(binDir, "onedrive-tui"), ".")
	gobuild.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+arch)
	gobuild.Stdout, gobuild.Stderr = os.Stdout, os.Stderr
	if err := gobuild.Run(); err != nil {
		return fmt.Errorf("go build: %w", err)
	}

	control := fmt.Sprintf(controlTemplate, version, arch, maintainer)
	if err := os.WriteFile(filepath.Join(debDir, "control"), []byte(control), 0o644); err != nil {
		return err
	}

	if err := os.MkdirAll("dist", 0o755); err != nil {
		return err
	}
	deb := filepath.Join("dist", fmt.Sprintf("onedrive-tui_%s_%s.deb", version, arch))
	pack := exec.Command("dpkg-deb", "--root-owner-group", "--build", stage, deb)
	pack.Stderr = os.Stderr
	if err := pack.Run(); err != nil {
		return fmt.Errorf("dpkg-deb: %w", err)
	}
	fmt.Println("Built", deb)
	return nil
}
