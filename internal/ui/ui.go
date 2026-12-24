// Package ui renders the terminal interface: colour, layout, prompts and progress.
package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// UI writes human output to Out. Colour and animation are only used on a terminal.
type UI struct {
	Out   io.Writer
	In    *os.File
	Color bool
	TTY   bool
	Quiet bool
	// Cancel is closed when the user presses Ctrl+C.
	Cancel <-chan struct{}
	mu     sync.Mutex
	blank  bool // the last line written was empty
}

// New builds a UI for the standard streams.
func New(noColor bool) *UI {
	tty := isTerminal(os.Stdout)
	// An older console that cannot draw the sequences gets plain numbered output.
	tty = tty && enableColour(os.Stdout)
	_ = enableColour(os.Stderr)
	color := tty && !noColor && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
	return &UI{Out: os.Stdout, In: os.Stdin, Color: color, TTY: tty}
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(info, null)
}

// Interactive reports whether questions can be asked.
func (u *UI) Interactive() bool { return u.TTY && isTerminal(u.In) }

func (u *UI) paint(code, s string) string {
	if !u.Color || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (u *UI) Bold(s string) string   { return u.paint("1", s) }
func (u *UI) Dim(s string) string    { return u.paint("2", s) }
func (u *UI) Accent(s string) string { return u.paint("38;5;75", s) }
func (u *UI) Green(s string) string  { return u.paint("38;5;77", s) }
func (u *UI) Yellow(s string) string { return u.paint("38;5;214", s) }
func (u *UI) Red(s string) string    { return u.paint("38;5;203", s) }

// Clean removes control characters so file names and server output cannot
// move the cursor or recolour the terminal.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, s)
}

func (u *UI) Println(a ...any) {
	if !u.Quiet {
		line := fmt.Sprintln(a...)
		u.blank = strings.HasSuffix(line, "\n\n") || line == "\n"
		fmt.Fprint(u.Out, line)
	}
}

func (u *UI) Printf(format string, a ...any) {
	if !u.Quiet {
		u.blank = false
		fmt.Fprintf(u.Out, format, a...)
	}
}

// Header prints the title line of a command.
func (u *UI) Header(command, context string) {
	line := "\n  " + u.Accent("▲") + " " + u.Bold("UpLoy") + "  " + command
	if context != "" {
		line += u.Dim(" · ") + u.Accent(context)
	}
	u.Println(line)
	u.Println()
}

// Section prints a small heading.
func (u *UI) Section(title string) { u.Println("  " + u.Bold(title)) }

func (u *UI) Success(s string) { u.Println("  " + u.Green("✓") + " " + s) }
func (u *UI) Warn(s string)    { u.Println("  " + u.Yellow("!") + " " + s) }
func (u *UI) Info(s string)    { u.Println("  " + u.Dim("·") + " " + s) }
func (u *UI) Hint(s string)    { u.Println("  " + u.Dim("→ "+s)) }

// KeyValues prints aligned label and value pairs.
func (u *UI) KeyValues(pairs [][2]string) {
	width := 0
	for _, p := range pairs {
		width = max(width, utf8.RuneCountInString(p[0]))
	}
	for _, p := range pairs {
		u.Println("  " + u.Dim(pad(p[0], width)) + "  " + p[1])
	}
}

func pad(s string, width int) string {
	if n := width - utf8.RuneCountInString(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}

// Table prints rows under dim headings. Cells must be plain text.
func (u *UI) Table(head []string, rows [][]string, style func(row, col int, padded string) string) {
	widths := make([]int, len(head))
	for i, h := range head {
		widths[i] = utf8.RuneCountInString(h)
	}
	for _, r := range rows {
		for i, c := range r {
			widths[i] = max(widths[i], utf8.RuneCountInString(c))
		}
	}
	line := "  "
	for i, h := range head {
		line += pad(h, widths[i]) + "   "
	}
	u.Println(u.Dim(strings.TrimRight(line, " ")))
	for ri, r := range rows {
		line = "  "
		for i, c := range r {
			cell := pad(c, widths[i])
			if style != nil {
				cell = style(ri, i, cell)
			}
			line += cell + "   "
		}
		u.Println(strings.TrimRight(line, " "))
	}
}

// Error prints what went wrong and what to do next.
func (u *UI) Error(w io.Writer, message, next string) {
	lines := strings.Split(message, "\n")
	if !u.blank {
		fmt.Fprintln(w)
	}
	fmt.Fprintln(w, "  "+u.Red("✗ "+Clean(lines[0])))
	for _, l := range lines[1:] {
		fmt.Fprintln(w, "    "+Clean(l))
	}
	if next != "" {
		for _, l := range strings.Split(next, "\n") {
			fmt.Fprintln(w, "    "+u.Dim("→ "+l))
		}
	}
	fmt.Fprintln(w)
}

var frames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// Step is one visible unit of work with a spinner and, optionally, a progress bar.
type Step struct {
	u       *UI
	label   string
	start   time.Time
	stop    chan struct{}
	done    chan struct{}
	current int64
	total   int64
}

// Step starts a step. Finish it with Done or Fail.
func (u *UI) Step(label string) *Step {
	s := &Step{u: u, label: label, start: time.Now(), stop: make(chan struct{}), done: make(chan struct{})}
	if !u.TTY || u.Quiet {
		close(s.done)
		return s
	}
	fmt.Fprint(u.Out, "\x1b[?25l")
	go func() {
		defer close(s.done)
		tick := time.NewTicker(90 * time.Millisecond)
		defer tick.Stop()
		for i := 0; ; i++ {
			u.mu.Lock()
			line := "  " + u.Accent(frames[i%len(frames)]) + " " + s.label
			if s.total > 0 {
				line += "  " + u.bar(s.current, s.total)
			}
			fmt.Fprint(u.Out, "\r\x1b[2K"+line)
			u.mu.Unlock()
			select {
			case <-s.stop:
				return
			case <-tick.C:
			}
		}
	}()
	return s
}

func (u *UI) bar(current, total int64) string {
	const width = 24
	ratio := min(float64(current)/float64(total), 1)
	full := int(ratio * width)
	return u.Accent(strings.Repeat("━", full)) + u.Dim(strings.Repeat("─", width-full)) +
		fmt.Sprintf(" %3.0f%%  %s", ratio*100, u.Dim(Bytes(current)+" of "+Bytes(total)))
}

// Progress updates the progress bar.
func (s *Step) Progress(current, total int64) {
	s.u.mu.Lock()
	s.current, s.total = current, total
	s.u.mu.Unlock()
}

func (s *Step) finish(mark, detail string) {
	select {
	case <-s.stop:
		return
	default:
	}
	close(s.stop)
	<-s.done
	line := "  " + mark + " " + s.label
	if detail != "" {
		line += "  " + s.u.Dim(detail)
	}
	if d := time.Since(s.start); d >= time.Second {
		line += s.u.Dim(fmt.Sprintf("  %.1fs", d.Seconds()))
	}
	if s.u.TTY && !s.u.Quiet {
		fmt.Fprint(s.u.Out, "\r\x1b[2K\x1b[?25h")
	}
	s.u.Println(line)
}

func (s *Step) Done(detail string) { s.finish(s.u.Green("✓"), detail) }
func (s *Step) Fail()              { s.finish(s.u.Red("✗"), "") }

// Bytes formats a size for people.
func Bytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// Plural returns "1 file" or "2 files".
func Plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
