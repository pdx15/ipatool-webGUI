package cmd

import "errors"

// Console pairing
//
// idevicepair asks the Apple TV for a PIN and then reads it with getch(): on
// Windows that call talks to the console input buffer of the process, so a PIN
// typed into the browser cannot reach it through a pipe. The GUI therefore runs
// the very same command in a console window of its own - one click, the same
// result as typing the command by hand - and follows the process until the
// window closes, so the device list can be refreshed afterwards.
//
// On macOS and Linux the PIN prompt honours a pipe, so the browser flow is used
// there and this file only carries the shared declaration.

// pairConsoleProcess is a pairing command running in its own console window.
type pairConsoleProcess interface {
	Pid() int
	Wait() error
	Kill() error
}

// errPairConsoleUnavailable is returned on platforms without the console
// pairing helper; the caller falls back to the copyable command.
var errPairConsoleUnavailable = errors.New("console pairing is not available on this platform")

// errPairConsoleStopped marks a console process that was closed from the GUI, so
// the job reports a cancellation instead of a failure.
var errPairConsoleStopped = errors.New("pairing was stopped")

// startPairConsoleProcess starts the pairing command in a console window. It is
// a variable so the tests can drive the job bookkeeping with a fake process.
var startPairConsoleProcess = startPairConsole
