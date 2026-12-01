package sandbox

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_selfCheck(t *testing.T) {
	t.Parallel()

	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

	tests := []struct {
		name      string
		output    RunOutput
		runErr    error
		wantErr   bool
		wantInErr string
	}{
		{
			name:   "passes",
			output: RunOutput{Run: &Result{Stdout: b64("sandbox self-check\n"), Status: StatusOK}},
		},
		{
			name:      "run fails",
			runErr:    errors.New("run: nsjail failed (exit status 255): [E] Couldn't launch the child process"),
			wantErr:   true,
			wantInErr: "Couldn't launch the child process",
		},
		{
			name:      "unexpected output",
			output:    RunOutput{Run: &Result{Stdout: b64("something else\n"), Status: StatusOK}},
			wantErr:   true,
			wantInErr: "something else",
		},
		{
			name:      "non-zero exit",
			output:    RunOutput{Run: &Result{Stdout: b64("sandbox self-check\n"), ExitCode: 1, Status: StatusOK}},
			wantErr:   true,
			wantInErr: "exit code 1",
		},
		{
			name:      "timeout",
			output:    RunOutput{Run: &Result{Status: StatusTimeout, ExitCode: 137}},
			wantErr:   true,
			wantInErr: string(StatusTimeout),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var sawScript string
			run := func(_ context.Context, rt Runtime, tmpDir, entryFile string, stdin []byte) (RunOutput, error) {
				assert.Equal(t, RuntimeBash, rt.Name())
				assert.Empty(t, stdin)
				b, err := os.ReadFile(filepath.Join(tmpDir, entryFile))
				require.NoError(t, err)
				sawScript = string(b)
				return tc.output, tc.runErr
			}

			err := selfCheck(context.Background(), run)
			assert.NotEmpty(t, sawScript, "the check script is written before running")
			if !tc.wantErr {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantInErr)
		})
	}
}
