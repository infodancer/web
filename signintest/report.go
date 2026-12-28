package signintest

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// report prints each step as it runs and photographs the page after it. Once a
// step has failed the rest are skipped.
type report struct {
	out    io.Writer
	dir    string // for screenshots
	err    error
	failed string // name of the step that failed
	passed int
	total  int
	notes  []string
}

var nonWord = regexp.MustCompile(`[^a-z0-9]+`)

func (r *report) step(p *page, name string, fn func() error) {
	if r.err != nil {
		return
	}
	r.total++
	r.notes = nil
	r.print(" - %02d %s ... ", r.total, name)
	r.err = fn()
	if r.err != nil {
		r.failed = name
		r.print("FAILED\n   %v\n", r.err)
	} else {
		r.passed++
		r.print("ok\n")
	}
	for _, n := range r.notes {
		r.print("   note: %s\n", n)
	}
	file := fmt.Sprintf("%02d-%s.png", r.total, strings.Trim(nonWord.ReplaceAllString(strings.ToLower(name), "-"), "-"))
	png, err := p.screenshot()
	if err == nil {
		err = os.WriteFile(filepath.Join(r.dir, file), png, 0o600)
	}
	if err != nil {
		r.print("   no screenshot: %v\n", err)
	}
}

// note adds a line under the step being run.
func (r *report) note(format string, a ...any) { r.notes = append(r.notes, fmt.Sprintf(format, a...)) }

func (r *report) print(format string, a ...any) { _, _ = fmt.Fprintf(r.out, format, a...) }
