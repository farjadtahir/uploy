//go:build !windows

package ui

import (
	"os"
	"os/exec"
	"strings"
)

func stty(in *os.File, args ...string) (string, error) {
	cmd := exec.Command("stty", args...)
	cmd.Stdin = in
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func setMode(in *os.File, args ...string) (restore func(), err error) {
	saved, err := stty(in, "-g")
	if err != nil {
		return nil, err
	}
	if _, err := stty(in, args...); err != nil {
		return nil, err
	}
	return func() { _, _ = stty(in, saved) }, nil
}

// hideTyping stops the terminal showing what is typed until restore is called.
func hideTyping(in *os.File) (restore func(), err error) { return setMode(in, "-echo") }

// keyByKey delivers each key as it is pressed, until restore is called.
func keyByKey(in *os.File) (restore func(), err error) {
	return setMode(in, "-icanon", "-echo", "-isig", "min", "1", "time", "0")
}

// enableColour prepares a terminal for colour. Unix terminals need nothing.
func enableColour(*os.File) bool { return true }
