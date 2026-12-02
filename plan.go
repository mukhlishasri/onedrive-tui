package main

import (
	"fmt"
	"strings"
)

// plan is what the client reports it would do during a trial run (--dry-run).
type plan struct {
	download     []string // OneDrive -> this computer
	deleteLocal  []string
	backedUp     []string // local files renamed before being replaced
	uploadNew    []string // this computer -> OneDrive
	uploadChange []string
	createOnline []string
	deleteOnline []string
	moved        []string
}

// planRules maps the client's log lines to plan entries. The wording comes
// from the client's sync engine (src/sync.d).
var planRules = []struct {
	prefix string
	dest   func(*plan) *[]string
}{
	{"Downloading file: ", func(p *plan) *[]string { return &p.download }},
	{"Deleting local file: ", func(p *plan) *[]string { return &p.deleteLocal }},
	{"Deleting local directory: ", func(p *plan) *[]string { return &p.deleteLocal }},
	{"Moving this local file to the configured 'Recycle Bin': ", func(p *plan) *[]string { return &p.deleteLocal }},
	{"Moving this local directory to the configured 'Recycle Bin': ", func(p *plan) *[]string { return &p.deleteLocal }},
	{"The local file to replace (", func(p *plan) *[]string { return &p.backedUp }},
	{"Uploading new file: ", func(p *plan) *[]string { return &p.uploadNew }},
	{"Uploading modified file: ", func(p *plan) *[]string { return &p.uploadChange }},
	{"Successfully created the remote directory ", func(p *plan) *[]string { return &p.createOnline }},
	{"Deleting item from Microsoft OneDrive: ", func(p *plan) *[]string { return &p.deleteOnline }},
	{"Deleting online folder from Microsoft OneDrive: ", func(p *plan) *[]string { return &p.deleteOnline }},
	{"Deleting online file from Microsoft OneDrive: ", func(p *plan) *[]string { return &p.deleteOnline }},
	{"Moving ", func(p *plan) *[]string { return &p.moved }},
}

// add records a line of client output if it describes a planned action.
func (p *plan) add(line string) {
	line = strings.TrimSpace(line)
	for _, r := range planRules {
		if !strings.HasPrefix(line, r.prefix) {
			continue
		}
		item := strings.TrimPrefix(line, r.prefix)
		for _, tail := range []string{" ... done", " ... failed!", " on Microsoft OneDrive"} {
			item = strings.TrimSuffix(item, tail)
		}
		if i := strings.Index(item, ") has been modified locally"); i >= 0 {
			item = item[:i]
		}
		item = strings.TrimPrefix(item, "./")
		dest := r.dest(p)
		*dest = append(*dest, item)
		return
	}
}

func (p *plan) total() int {
	return len(p.download) + len(p.deleteLocal) + len(p.backedUp) + len(p.uploadNew) +
		len(p.uploadChange) + len(p.createOnline) + len(p.deleteOnline) + len(p.moved)
}

const planGroupLimit = 300

// render lists the plan grouped by direction.
func (p *plan) render() string {
	var b strings.Builder
	if p.total() == 0 {
		b.WriteString(boldStyle.Render("Nothing needs to be transferred.") + "\n\n")
		b.WriteString("Your local folder and OneDrive already match. The resync will only rebuild\n")
		b.WriteString("the client's local database.\n")
		return b.String()
	}

	group := func(style func(...string) string, mark, what string, items []string) {
		if len(items) == 0 {
			return
		}
		b.WriteString("  " + style(fmt.Sprintf("%s %s (%d)", mark, what, len(items))) + "\n")
		for i, it := range items {
			if i == planGroupLimit {
				b.WriteString(mutedStyle.Render(fmt.Sprintf("      … and %d more (press tab for the full output)", len(items)-i)) + "\n")
				break
			}
			b.WriteString("      " + it + "\n")
		}
	}
	section := func(title string, n int, body func()) {
		if n == 0 {
			return
		}
		b.WriteString(boldStyle.Render(title) + "\n")
		body()
		b.WriteString("\n")
	}

	section("From OneDrive to this computer", len(p.download)+len(p.deleteLocal)+len(p.backedUp), func() {
		group(goodStyle.Render, "↓", "Download", p.download)
		group(badStyle.Render, "✗", "Delete from this computer", p.deleteLocal)
		group(warnStyle.Render, "!", "Changed locally, kept as a renamed backup copy", p.backedUp)
	})
	section("From this computer to OneDrive", len(p.uploadNew)+len(p.uploadChange)+len(p.createOnline)+len(p.deleteOnline), func() {
		group(goodStyle.Render, "↑", "Upload new", p.uploadNew)
		group(goodStyle.Render, "↑", "Upload changed", p.uploadChange)
		group(goodStyle.Render, "+", "Create folder on OneDrive", p.createOnline)
		group(badStyle.Render, "✗", "Delete from OneDrive", p.deleteOnline)
	})
	section("Other", len(p.moved), func() {
		group(mutedStyle.Render, "→", "Move or rename", p.moved)
	})
	b.WriteString(mutedStyle.Render("This list comes from the client's own trial run. Nothing has been changed yet."))
	return b.String()
}
