package generate

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
	"gopkg.in/yaml.v3"
)

// RecurringFile is where a --jobs app keeps its schedules, Rails 8's
// config/recurring.yml: environments at the top level, named entries under
// each, read by app/jobs/recurring.go.
const RecurringFile = "config/recurring.yml"

// RecurringEnv is the section `bogie g job --every` writes to. Production
// only, as in Rails, so a generated schedule never fires on a laptop until
// someone copies it under development: on purpose.
const RecurringEnv = "production"

// Schedule is what --every or --interval asked for: exactly one of a cron
// schedule and a Go duration, or neither for a job with no schedule.
type Schedule struct {
	Cron     string
	Interval string
}

// IsZero reports whether no schedule was asked for.
func (s Schedule) IsZero() bool { return s.Cron == "" && s.Interval == "" }

// ParseSchedule validates --every and --interval before anything is written.
// every is a schedule robfig/cron's ParseStandard accepts (five fields, a
// descriptor such as @daily, or a CRON_TZ= prefix); interval is a positive Go
// duration. They are exclusive. The values returned are trimmed, so the file
// carries the schedule that was validated.
func ParseSchedule(every, interval string) (Schedule, error) {
	e, i := strings.TrimSpace(every), strings.TrimSpace(interval)
	if every != "" && e == "" {
		return Schedule{}, fmt.Errorf("--every is a cron schedule, for example \"0 9 * * *\"")
	}
	if interval != "" && i == "" {
		return Schedule{}, fmt.Errorf("--interval is a duration, for example 15m")
	}
	if e != "" && i != "" {
		return Schedule{}, fmt.Errorf("--every and --interval are exclusive; give one")
	}
	if e != "" {
		if _, err := cron.ParseStandard(e); err != nil {
			return Schedule{}, fmt.Errorf("--every %q is not a cron schedule (%v): five fields, as in \"0 9 * * *\", or @daily, or CRON_TZ=UTC 0 9 * * *", e, err)
		}
	}
	if i != "" {
		d, err := time.ParseDuration(i)
		if err != nil {
			return Schedule{}, fmt.Errorf("--interval %q is not a duration (%v): for example 15m or 1h30m", i, err)
		}
		if d <= 0 {
			return Schedule{}, fmt.Errorf("--interval %q must be positive", i)
		}
	}
	return Schedule{Cron: e, Interval: i}, nil
}

// recurringEntry is the part of an entry the generators read back.
type recurringEntry struct {
	Job      string `yaml:"job"`
	Cron     string `yaml:"cron"`
	Interval string `yaml:"interval"`
}

// entryLines is the entry `g job` writes, indented as the template's.
func entryLines(name string, s Schedule) string {
	if s.Cron != "" {
		return fmt.Sprintf("  %s:\n    cron: %q\n", name, s.Cron)
	}
	return fmt.Sprintf("  %s:\n    interval: %s\n", name, s.Interval)
}

// AddRecurring adds the entry name under production: in src, a
// config/recurring.yml, keeping every comment and entry already there: it is
// a text insert at the end of the section, before the next environment. A
// file without a production: section gets one at the end. present reports an
// entry of that name with the same schedule already there, in which case src
// comes back unchanged; one with another schedule is an error, since the file
// is the developer's to edit.
func AddRecurring(src []byte, name string, s Schedule) (out []byte, present bool, err error) {
	if s.IsZero() {
		return src, false, fmt.Errorf("no schedule for %s", name)
	}
	doc, err := recurringDoc(src)
	if err != nil {
		return nil, false, err
	}
	if doc != nil {
		if section := mappingValue(doc, RecurringEnv); section != nil && section.Kind == yaml.MappingNode {
			if existing := mappingValue(section, name); existing != nil {
				var e recurringEntry
				_ = existing.Decode(&e)
				if strings.TrimSpace(e.Cron) == s.Cron && strings.TrimSpace(e.Interval) == s.Interval && (e.Job == "" || e.Job == name) {
					return src, true, nil
				}
				return nil, false, fmt.Errorf("%s already schedules %s.%s differently; edit it there", RecurringFile, RecurringEnv, name)
			}
		} else if section != nil && section.Kind != yaml.ScalarNode {
			return nil, false, fmt.Errorf("%s: %s: is not a map of entries", RecurringFile, RecurringEnv)
		}
	}

	text := string(src)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	lines := strings.SplitAfter(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	start := -1
	for i, l := range lines {
		if key, ok := topLevelKey(l); ok && key == RecurringEnv {
			if rest := strings.TrimSpace(strings.SplitN(strings.TrimRight(l, "\n"), ":", 2)[1]); rest != "" && !strings.HasPrefix(rest, "#") {
				// production: {} or production: ~ — nothing to append to.
				return nil, false, fmt.Errorf("%s: write %s: on a line of its own to add entries under it", RecurringFile, RecurringEnv)
			}
			start = i
			break
		}
	}
	entry := entryLines(name, s)
	if start < 0 {
		sep := ""
		if text != "" && !strings.HasSuffix(text, "\n\n") {
			sep = "\n"
		}
		return []byte(text + sep + RecurringEnv + ":\n" + entry), false, nil
	}
	// The section runs to the next top-level key; the entry goes after its
	// last line that is not blank, so blank lines before the next
	// environment stay where they were.
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if _, ok := topLevelKey(lines[i]); ok {
			end = i
			break
		}
	}
	at := end
	for at > start+1 && strings.TrimSpace(lines[at-1]) == "" {
		at--
	}
	var b strings.Builder
	for _, l := range lines[:at] {
		b.WriteString(l)
	}
	b.WriteString(entry)
	for _, l := range lines[at:] {
		b.WriteString(l)
	}
	return []byte(b.String()), false, nil
}

// RemoveRecurring takes out of src every entry, in any environment, named
// name or enqueueing job: name, and reports each as env.entry. Comments and
// the other entries stay as they were.
func RemoveRecurring(src []byte, name string) (out []byte, removed []string, err error) {
	doc, err := recurringDoc(src)
	if err != nil || doc == nil {
		return src, nil, err
	}
	lines := strings.SplitAfter(string(src), "\n")
	drop := map[int]bool{}
	for i := 0; i+1 < len(doc.Content); i += 2 {
		env, section := doc.Content[i], doc.Content[i+1]
		if section.Kind != yaml.MappingNode {
			continue
		}
		for j := 0; j+1 < len(section.Content); j += 2 {
			key, value := section.Content[j], section.Content[j+1]
			var e recurringEntry
			_ = value.Decode(&e)
			if key.Value != name && e.Job != name {
				continue
			}
			removed = append(removed, env.Value+"."+key.Value)
			// The entry is its key's line and every line after it indented
			// deeper, up to the first blank or shallower one: the commented
			// examples beside it sit at the key's depth and stay.
			first := key.Line - 1
			drop[first] = true
			for k := first + 1; k < len(lines); k++ {
				l := strings.TrimRight(lines[k], "\n")
				if strings.TrimSpace(l) == "" || indent(l) <= key.Column-1 {
					break
				}
				drop[k] = true
			}
		}
	}
	if len(removed) == 0 {
		return src, nil, nil
	}
	var b strings.Builder
	for i, l := range lines {
		if !drop[i] {
			b.WriteString(l)
		}
	}
	return []byte(b.String()), removed, nil
}

// recurringDoc parses src into its top-level mapping, or nil for a file of
// only comments.
func recurringDoc(src []byte) (*yaml.Node, error) {
	var root yaml.Node
	if err := yaml.NewDecoder(bytes.NewReader(src)).Decode(&root); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, nil
		}
		return nil, fmt.Errorf("%s: %w", RecurringFile, err)
	}
	if len(root.Content) == 0 {
		return nil, nil
	}
	doc := root.Content[0]
	if doc.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s: the top level is not a map of environments", RecurringFile)
	}
	return doc, nil
}

func mappingValue(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// topLevelKey is the key a line opens at column 0, if it opens one.
func topLevelKey(line string) (string, bool) {
	if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' || line[0] == '\n' {
		return "", false
	}
	key, _, ok := strings.Cut(line, ":")
	return strings.TrimSpace(key), ok
}

func indent(line string) int {
	return len(line) - len(strings.TrimLeft(line, " \t"))
}
