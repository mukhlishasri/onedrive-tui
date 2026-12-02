// onedrive-tui is a terminal interface for the abraunegg/onedrive client.
package main

import (
	"fmt"
	"os"
	"os/exec"

	tea "github.com/charmbracelet/bubbletea"
)

// version is set by the packager with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "--version" || os.Args[1] == "-v") {
		fmt.Println("onedrive-tui", version)
		return
	}
	if _, err := exec.LookPath("onedrive"); err != nil {
		fmt.Fprintln(os.Stderr, "The OneDrive client was not found.")
		fmt.Fprintln(os.Stderr, "Install abraunegg/onedrive first: https://github.com/abraunegg/onedrive")
		os.Exit(1)
	}
	if _, err := tea.NewProgram(newModel(), tea.WithAltScreen()).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "onedrive-tui:", err)
		os.Exit(1)
	}
}
