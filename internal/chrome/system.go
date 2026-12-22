package chrome

// The two child processes behind the Reader's ports.

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// System returns the Reader over this user's Google Chrome and Keychain.
func System() *Reader {
	home, _ := os.UserHomeDir()
	return New(runtime.GOOS, filepath.Join(home, "Library", "Application Support", "Google", "Chrome"), runSQLite, keychainPassword)
}

func runSQLite(ctx context.Context, uri, sql string) ([]byte, error) {
	// -init /dev/null: a user's ~/.sqliterc must not change the output.
	return output(exec.CommandContext(ctx, "/usr/bin/sqlite3", "-init", "/dev/null", "-readonly", "-json", uri, sql))
}

func keychainPassword(ctx context.Context) (string, error) {
	secret, err := output(exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-w", "-s", "Chrome Safe Storage"))
	return strings.TrimSuffix(string(secret), "\n"), err
}

// output runs command and returns its stdout; a failure carries stderr, never stdout.
func output(command *exec.Cmd) ([]byte, error) {
	var stderr bytes.Buffer
	command.Stderr = &stderr
	stdout, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout, nil
}
