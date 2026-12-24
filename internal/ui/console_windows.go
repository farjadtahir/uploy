package ui

import (
	"os"
	"syscall"
)

const (
	processedInput = 0x0001
	lineInput      = 0x0002
	echoInput      = 0x0004
	virtualInput   = 0x0200 // arrow keys arrive as they do on Unix
	virtualOutput  = 0x0004 // colour and cursor sequences are understood
)

var setConsoleMode = syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleMode")

func changeMode(f *os.File, clear, set uint32) (restore func(), err error) {
	handle := syscall.Handle(f.Fd())
	var saved uint32
	if err := syscall.GetConsoleMode(handle, &saved); err != nil {
		return nil, err
	}
	if ok, _, err := setConsoleMode.Call(uintptr(handle), uintptr(saved&^clear|set)); ok == 0 {
		return nil, err
	}
	return func() { _, _, _ = setConsoleMode.Call(uintptr(handle), uintptr(saved)) }, nil
}

// hideTyping stops the console showing what is typed until restore is called.
func hideTyping(in *os.File) (restore func(), err error) { return changeMode(in, echoInput, 0) }

// keyByKey delivers each key as it is pressed, until restore is called.
func keyByKey(in *os.File) (restore func(), err error) {
	return changeMode(in, processedInput|lineInput|echoInput, virtualInput)
}

// enableColour turns on colour for a console, and reports whether it can show it.
func enableColour(out *os.File) bool {
	_, err := changeMode(out, 0, virtualOutput)
	return err == nil
}
