package ui

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ErrCancelled is returned when the user aborts a question.
var ErrCancelled = errors.New("cancelled, nothing was changed")

// readLine reads one line without buffering past it, so later prompts keep their
// input. It gives up when the command is interrupted.
func (u *UI) readLine() (string, error) {
	type reply struct {
		line string
		err  error
	}
	got := make(chan reply, 1)
	go func() {
		var b []byte
		one := make([]byte, 1)
		for {
			n, err := u.In.Read(one)
			if n == 1 {
				if one[0] == '\n' {
					got <- reply{strings.TrimSpace(string(b)), nil}
					return
				}
				b = append(b, one[0])
			}
			if err != nil {
				got <- reply{"", ErrCancelled}
				return
			}
		}
	}()
	select {
	case r := <-got:
		return r.line, r.err
	case <-u.Cancel:
		return "", ErrCancelled
	}
}

// answered replaces the question just typed with a tidy record of the answer.
func (u *UI) answered(question, answer string, width int) {
	// Only rewrite lines that cannot have wrapped.
	if !u.TTY || width >= 78 {
		return
	}
	fmt.Fprintf(u.Out, "\x1b[1A\r\x1b[2K  %s %s  %s\n", u.Green("✓"), question, u.Accent(Clean(answer)))
}

// prompt shows one question and reads the reply. It returns the visible width.
func (u *UI) prompt(question, hint string) (string, int, error) {
	u.blank = false
	line := "  " + u.Accent("?") + " " + u.Bold(question)
	width := 5 + utf8.RuneCountInString(question)
	if hint != "" {
		line += " " + u.Dim(hint)
		width += 1 + utf8.RuneCountInString(hint)
	}
	fmt.Fprint(u.Out, line+" ")
	answer, err := u.readLine()
	if err != nil {
		fmt.Fprintln(u.Out)
	}
	return answer, width + utf8.RuneCountInString(answer), err
}

// Ask asks for text, offering a default and repeating until validate accepts.
func (u *UI) Ask(question, hint, def string, validate func(string) error) (string, error) {
	if def != "" {
		hint = strings.TrimSpace(hint + " (" + def + ")")
	}
	for {
		answer, width, err := u.prompt(question, hint)
		if err != nil {
			return "", err
		}
		if answer == "" {
			answer = def
		}
		if validate != nil {
			if err := validate(answer); err != nil {
				fmt.Fprintln(u.Out, "    "+u.Red(err.Error()))
				continue
			}
		}
		shown := answer
		if shown == "" {
			shown = "skipped"
		}
		u.answered(question, shown, max(width, 6+utf8.RuneCountInString(question+shown)))
		return answer, nil
	}
}

// Confirm asks a yes or no question.
func (u *UI) Confirm(question string, def bool) (bool, error) {
	hint := "[y/N]"
	if def {
		hint = "[Y/n]"
	}
	answer, width, err := u.prompt(question, hint)
	if err != nil {
		return false, err
	}
	yes := def
	if answer != "" {
		yes = strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes")
	}
	shown := "no"
	if yes {
		shown = "yes"
	}
	u.answered(question, shown, width)
	return yes, nil
}

// Secret asks for a value without showing it.
func (u *UI) Secret(question string) (string, error) {
	saved, err := stty(u.In, "-g")
	if err != nil {
		return "", errors.New("cannot hide typing here; set password_env for this target")
	}
	if _, err := stty(u.In, "-echo"); err != nil {
		return "", err
	}
	defer func() { _, _ = stty(u.In, saved) }()
	answer, _, err := u.prompt(question, "")
	fmt.Fprintln(u.Out)
	return answer, err
}

// Option is one choice in Select.
type Option struct{ Value, Label, Note string }

func stty(in *os.File, args ...string) (string, error) {
	cmd := exec.Command("stty", args...)
	cmd.Stdin = in
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// Select lets the user choose with the arrow keys, falling back to numbers.
func (u *UI) Select(question string, options []Option, def int) (string, error) {
	u.blank = false
	fmt.Fprintln(u.Out, "  "+u.Accent("?")+" "+u.Bold(question))
	saved, err := stty(u.In, "-g")
	if err == nil {
		_, err = stty(u.In, "-icanon", "-echo", "-isig", "min", "1", "time", "0")
	}
	if err != nil {
		return u.selectByNumber(options, def)
	}
	defer func() {
		_, _ = stty(u.In, saved)
		fmt.Fprint(u.Out, "\x1b[?25h")
	}()
	fmt.Fprint(u.Out, "\x1b[?25l")

	cursor := def
	draw := func() {
		for i, o := range options {
			mark, label := "  ", o.Label
			if i == cursor {
				mark, label = u.Accent("❯ "), u.Accent(o.Label)
			}
			fmt.Fprintf(u.Out, "\x1b[2K    %s%s  %s\n", mark, label, u.Dim(o.Note))
		}
	}
	draw()
	reader := bufio.NewReader(u.In)
	for {
		key, err := reader.ReadByte()
		if err != nil {
			return "", ErrCancelled
		}
		switch key {
		case '\r', '\n':
			fmt.Fprintf(u.Out, "\x1b[%dA\r\x1b[J  %s %s  %s\n", len(options)+1, u.Green("✓"), question, u.Accent(options[cursor].Label))
			return options[cursor].Value, nil
		case 3, 4, 'q':
			return "", ErrCancelled
		case 'k':
			cursor = (cursor + len(options) - 1) % len(options)
		case 'j':
			cursor = (cursor + 1) % len(options)
		case 27:
			if b, _ := reader.ReadByte(); b != '[' {
				return "", ErrCancelled
			}
			switch b, _ := reader.ReadByte(); b {
			case 'A':
				cursor = (cursor + len(options) - 1) % len(options)
			case 'B':
				cursor = (cursor + 1) % len(options)
			}
		}
		fmt.Fprintf(u.Out, "\x1b[%dA", len(options))
		draw()
	}
}

func (u *UI) selectByNumber(options []Option, def int) (string, error) {
	for i, o := range options {
		fmt.Fprintf(u.Out, "    %d. %s  %s\n", i+1, o.Label, u.Dim(o.Note))
	}
	answer, err := u.Ask("Number", "", strconv.Itoa(def+1), func(s string) error {
		if n, err := strconv.Atoi(s); err != nil || n < 1 || n > len(options) {
			return fmt.Errorf("enter a number from 1 to %d", len(options))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	n, _ := strconv.Atoi(answer)
	return options[n-1].Value, nil
}
