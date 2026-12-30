package edit

import (
	"fmt"
	"regexp"
	"strings"
)

// Manifest carries a change to an application's blocks into cuttle.yaml:
// where the block runs (mapping:) and the events an operator may send it
// (server.events). place is Device or Device.Resource for "place". changed is
// false when the manifest doesn't mention the block.
func Manifest(yaml, do, name, to string) (out string, changed bool, err error) {
	lines := strings.SplitAfter(yaml, "\n")
	mapAt, last := -1, -1
	entry := regexp.MustCompile(`(?i)^(\s+)(["']?)` + regexp.QuoteMeta(name) + `(["']?\s*:\s*)([\w.]+)(.*)$`)
	hit := -1
	for i, l := range lines {
		if mapAt < 0 {
			if strings.HasPrefix(l, "mapping:") {
				mapAt = i
				if rest, _, _ := strings.Cut(strings.TrimPrefix(l, "mapping:"), "#"); strings.TrimSpace(rest) != "" {
					return yaml, false, fmt.Errorf("mapping: in cuttle.yaml is on one line; change %s there by hand", name)
				}
			}
			continue
		}
		if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "#") {
			if l[0] != ' ' && l[0] != '\t' {
				break
			}
			last = i
			if entry.MatchString(strings.TrimRight(l, "\r\n")) {
				hit = i
			}
		}
	}
	switch do {
	case "place":
		switch {
		case hit >= 0:
			lines[hit] = entry.ReplaceAllString(strings.TrimRight(lines[hit], "\r\n"), "${1}${2}"+name+"${3}"+to+"${5}") + "\n"
		case mapAt >= 0:
			at := max(mapAt, last)
			if !strings.HasSuffix(lines[at], "\n") {
				lines[at] += "\n"
			}
			lines[at] += "  " + name + ": " + to + "\n"
		default:
			if !strings.HasSuffix(yaml, "\n") {
				lines = append(lines, "\n")
			}
			lines = append(lines, "\nmapping:\n  "+name+": "+to+"\n")
		}
	case "delete":
		if hit >= 0 {
			lines[hit] = ""
		}
	case "rename":
		if hit >= 0 {
			lines[hit] = entry.ReplaceAllString(strings.TrimRight(lines[hit], "\r\n"), "${1}${2}"+to+"${3}${4}${5}") + "\n"
		}
	}
	// events: [ctl.START, ctl.STOP], or one "- ctl.START" a line.
	in, ev := false, regexp.MustCompile(`(?i)([\[,\s"'-])`+regexp.QuoteMeta(name)+`\.(\w+)`)
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "events:") {
			in = true
		} else if in && !strings.HasPrefix(t, "-") && !strings.HasPrefix(t, "#") {
			in = false
		}
		if !in || !ev.MatchString(l) {
			continue
		}
		code, note, hash := strings.Cut(l, "#")
		if do == "rename" {
			code = ev.ReplaceAllString(code, "${1}"+to+".${2}")
		} else if do == "delete" {
			if strings.HasPrefix(t, "-") {
				lines[i] = ""
				continue
			}
			code = regexp.MustCompile(`(?i)([\[,]\s*)`+regexp.QuoteMeta(name)+`\.\w+\s*`).ReplaceAllString(code, "${1}")
			code = regexp.MustCompile(`,(\s*,)+`).ReplaceAllString(code, ",")
			code = regexp.MustCompile(`\[\s*,\s*`).ReplaceAllString(code, "[")
			code = regexp.MustCompile(`,\s*\]`).ReplaceAllString(code, "]")
		}
		lines[i] = code
		if hash {
			lines[i] += "#" + note
		}
	}
	out = strings.Join(lines, "")
	return out, out != yaml, nil
}
