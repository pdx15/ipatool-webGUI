//go:build !windows

package cmd

// startPairConsole is only implemented on Windows, where idevicepair reads the
// PIN with getch() and a pipe cannot feed it. macOS and Linux accept the PIN
// through stdin, so the browser flow is used there and this stays unavailable.
func startPairConsole(pairTool string, args []string) (pairConsoleProcess, error) {
	return nil, errPairConsoleUnavailable
}
