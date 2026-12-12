//go:build windows

package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

const (
	createNewConsole         = 0x00000010
	createUnicodeEnvironment = 0x00000400
	waitInfinite             = 0xFFFFFFFF
)

// windowsConsoleProcess is idevicepair running in a console window of its own.
type windowsConsoleProcess struct {
	handle syscall.Handle
	pid    int
	killed atomic.Bool
}

func (p *windowsConsoleProcess) Pid() int { return p.pid }

// Wait blocks until the console closes and reports a non-zero exit code as an
// error, so the pairing job can tell "the user typed the PIN" from "the window
// was closed".
func (p *windowsConsoleProcess) Wait() error {
	defer func() { _ = syscall.CloseHandle(p.handle) }()

	if _, err := syscall.WaitForSingleObject(p.handle, waitInfinite); err != nil {
		return err
	}

	var code uint32
	if err := syscall.GetExitCodeProcess(p.handle, &code); err != nil {
		return err
	}
	if code == 0 {
		return nil
	}
	if p.killed.Load() {
		return errPairConsoleStopped
	}
	return fmt.Errorf("idevicepair exited with code %d", code)
}

func (p *windowsConsoleProcess) Kill() error {
	p.killed.Store(true)
	return syscall.TerminateProcess(p.handle, 1)
}

// startPairConsole runs the pairing command in a fresh console window. The child
// is created without STARTF_USESTDHANDLES and with CREATE_NEW_CONSOLE, so it owns
// a real console: the PIN prompt is visible and getch() receives the keystrokes.
// exec.Cmd cannot be used for this - it always redirects the standard handles to
// files, and a console program would then print into nothing.
func startPairConsole(pairTool string, args []string) (pairConsoleProcess, error) {
	if pairTool == "" {
		return nil, errPairConsoleUnavailable
	}

	commandLine := syscall.EscapeArg(pairTool)
	for _, arg := range args {
		commandLine += " " + syscall.EscapeArg(arg)
	}

	cmdLinePtr, err := syscall.UTF16PtrFromString(commandLine)
	if err != nil {
		return nil, fmt.Errorf("failed to build the pairing command: %w", err)
	}

	var workDir *uint16
	if dir := filepath.Dir(pairTool); dir != "" {
		if ptr, err := syscall.UTF16PtrFromString(dir); err == nil {
			workDir = ptr
		}
	}

	env, err := windowsEnvironmentBlock(append(os.Environ(), toolEnv()...))
	if err != nil {
		return nil, err
	}

	var startup syscall.StartupInfo
	startup.Cb = uint32(unsafe.Sizeof(startup))

	var process syscall.ProcessInformation
	err = syscall.CreateProcess(
		nil,
		cmdLinePtr,
		nil,
		nil,
		false,
		createNewConsole|createUnicodeEnvironment,
		&env[0],
		workDir,
		&startup,
		&process,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to open the pairing console: %w", err)
	}

	_ = syscall.CloseHandle(process.Thread)
	return &windowsConsoleProcess{handle: process.Process, pid: int(process.ProcessId)}, nil
}

// windowsEnvironmentBlock encodes the environment the way CreateProcess expects
// it: UTF-16 entries separated by NUL, closed by a second NUL.
func windowsEnvironmentBlock(env []string) ([]uint16, error) {
	block := make([]uint16, 0, len(env)*8)

	for _, entry := range env {
		if entry == "" || strings.ContainsRune(entry, 0) {
			continue
		}
		block = append(block, utf16.Encode([]rune(entry))...)
		block = append(block, 0)
	}
	if len(block) == 0 {
		return nil, fmt.Errorf("the environment is empty")
	}

	return append(block, 0), nil
}
