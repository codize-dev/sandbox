package sandbox

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
)

const (
	selfCheckScript = "echo 'sandbox self-check'\n"
	selfCheckOutput = "sandbox self-check\n"
)

// runFunc is the signature of Runner.Run, taken by selfCheck so the check
// can be tested without nsjail.
type runFunc func(ctx context.Context, rt Runtime, tmpDir, entryFile string, stdin []byte) (RunOutput, error)

// SelfCheck runs one small bash program through nsjail and returns an error
// unless it prints the expected output and exits 0. nsjail refuses to start
// a program when the host does not let it set up the jail (for example when
// a namespace, rlimit or no_new_privs cannot be applied), and every request
// would then fail; checking once at startup turns that into a server that
// does not start, with nsjail's reason in the error.
func (r *Runner) SelfCheck(ctx context.Context) error {
	return selfCheck(ctx, r.Run)
}

func selfCheck(ctx context.Context, run runFunc) error {
	rt, err := LookupRuntime(RuntimeBash)
	if err != nil {
		return fmt.Errorf("self-check: %w", err)
	}

	tmpDir, err := os.MkdirTemp("", "sandbox-self-check-*")
	if err != nil {
		return fmt.Errorf("self-check: failed to create temp directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	const entryFile = "self-check.sh"
	if err := os.WriteFile(filepath.Join(tmpDir, entryFile), []byte(selfCheckScript), 0644); err != nil {
		return fmt.Errorf("self-check: failed to write script: %w", err)
	}

	output, err := run(ctx, rt, tmpDir, entryFile, nil)
	if err != nil {
		return fmt.Errorf("self-check: %w", err)
	}

	result := output.Run
	if result.Status != StatusOK || result.ExitCode != 0 {
		return fmt.Errorf("self-check: program ended with status %s, exit code %d", result.Status, result.ExitCode)
	}
	stdout, err := base64.StdEncoding.DecodeString(result.Stdout)
	if err != nil {
		return fmt.Errorf("self-check: failed to decode stdout: %w", err)
	}
	if string(stdout) != selfCheckOutput {
		return fmt.Errorf("self-check: unexpected output %q, want %q", stdout, selfCheckOutput)
	}
	return nil
}
