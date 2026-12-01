package sandbox

import (
	"fmt"
	"os/exec"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func Test_resolveSignal(t *testing.T) {
	t.Parallel()

	sigkill := unix.SignalName(syscall.SIGKILL)
	sighup := unix.SignalName(syscall.SIGHUP)
	sigsegv := unix.SignalName(syscall.SIGSEGV)

	tests := []struct {
		name     string
		exitCode int
		log      string
		want     *string
	}{
		{
			name:     "SIGKILL with signal log",
			exitCode: 137,
			log:      "terminated with signal: SIGKILL (9), (PIDs left: 0)",
			want:     &sigkill,
		},
		{
			name:     "SIGHUP with signal log",
			exitCode: 129,
			log:      "terminated with signal: SIGHUP (1), (PIDs left: 0)",
			want:     &sighup,
		},
		{
			name:     "SIGSEGV with signal log",
			exitCode: 139,
			log:      "terminated with signal: SIGSEGV (11), (PIDs left: 0)",
			want:     &sigsegv,
		},
		{
			name:     "exit code 137 without signal log",
			exitCode: 137,
			log:      "exited with status: 137",
			want:     nil,
		},
		{
			name:     "exit code 139 without signal log",
			exitCode: 139,
			log:      "exited with status: 139",
			want:     nil,
		},
		{
			name:     "exit code exactly 128 with signal log",
			exitCode: 128,
			log:      "terminated with signal: SIGKILL (9), (PIDs left: 0)",
			want:     nil,
		},
		{
			name:     "exit code 0 no signal",
			exitCode: 0,
			log:      "exited with status: 0",
			want:     nil,
		},
		{
			name:     "exit code 1 no signal",
			exitCode: 1,
			log:      "exited with status: 1",
			want:     nil,
		},
		{
			name:     "empty log with signal-like exit code",
			exitCode: 137,
			log:      "",
			want:     nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := resolveSignal(tc.exitCode, tc.log)
			assert.Equal(t, tc.want, got)
		})
	}
}

func Test_collectResult(t *testing.T) {
	t.Parallel()

	sigsegv := unix.SignalName(syscall.SIGSEGV)
	sigkill := unix.SignalName(syscall.SIGKILL)
	sigsys := unix.SignalName(syscall.SIGSYS)

	makeExitError := func(t *testing.T, code int) error {
		t.Helper()
		cmd := exec.Command("/bin/sh", "-c", fmt.Sprintf("exit %d", code))
		err := cmd.Run()
		if err == nil {
			t.Fatal("expected non-zero exit")
		}
		return err
	}

	tests := []struct {
		name       string
		exitCode   int
		logStr     string
		wantStatus Status
		wantSignal *string
	}{
		{
			name:       "clean exit",
			exitCode:   0,
			logStr:     "",
			wantStatus: StatusOK,
			wantSignal: nil,
		},
		{
			name:       "non-zero exit without signal",
			exitCode:   1,
			logStr:     "exited with status: 1",
			wantStatus: StatusOK,
			wantSignal: nil,
		},
		{
			name:       "signal-like exit code without nsjail log",
			exitCode:   139,
			logStr:     "exited with status: 139",
			wantStatus: StatusOK,
			wantSignal: nil,
		},
		{
			name:       "SIGSEGV with nsjail log",
			exitCode:   139,
			logStr:     "terminated with signal: SIGSEGV (11), (PIDs left: 0)",
			wantStatus: StatusSignal,
			wantSignal: &sigsegv,
		},
		{
			name:       "SIGKILL with nsjail log (non-timeout)",
			exitCode:   137,
			logStr:     "terminated with signal: SIGKILL (9), (PIDs left: 0)",
			wantStatus: StatusSignal,
			wantSignal: &sigkill,
		},
		{
			name:       "SIGSYS with nsjail log",
			exitCode:   128 + int(syscall.SIGSYS),
			logStr:     fmt.Sprintf("terminated with signal: SIGSYS (%d), (PIDs left: 0)", syscall.SIGSYS),
			wantStatus: StatusSignal,
			wantSignal: &sigsys,
		},
		{
			name:       "timeout takes precedence over signal",
			exitCode:   137,
			logStr:     "run time >= time limit\nterminated with signal: SIGKILL (9), (PIDs left: 0)",
			wantStatus: StatusTimeout,
			wantSignal: &sigkill,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e := &execution{}

			var waitErr error
			if tc.exitCode != 0 {
				waitErr = makeExitError(t, tc.exitCode)
			}

			result, err := e.collectResult(waitErr, tc.logStr, 0)
			require.NoError(t, err)
			assert.Equal(t, tc.wantStatus, result.Status)
			assert.Equal(t, tc.wantSignal, result.Signal)
		})
	}
}

// Test_collectResult_nsjailFailure covers nsjail failing on its own instead of
// running the program to an end. The logs are what nsjail wrote in each case,
// trimmed to the lines that matter; nsjail exits 255 in all of them.
func Test_collectResult_nsjailFailure(t *testing.T) {
	t.Parallel()

	waitErr := exec.Command("/bin/sh", "-c", "exit 255").Run()
	require.Error(t, waitErr)

	tests := []struct {
		name      string
		logStr    string
		stderr    string
		wantInErr []string
	}{
		{
			// nsjail still logs the child as exited with status 255.
			name: "mount failure",
			logStr: "[I][2026-12-01T02:01:33+0000] Mode: STANDALONE_ONCE\n" +
				"[W][2026-12-01T02:01:33+0000][1] mountSinglePoint():299 mount('/mise/ruby' -> '/run/user/nsjail.0.root//mise/ruby'): No such file or directory\n" +
				"[E][2026-12-01T02:01:33+0000][1] buildMountTree():480 Failed to mount mandatory point: '/mise/ruby'\n" +
				"[E][2026-12-01T02:01:33+0000][1] initCloneNs():263 Failed to build mount tree\n" +
				"[F][2026-12-01T02:01:33+0000][1] runChild():561 Launching child process failed\n" +
				"[W][2026-12-01T02:01:33+0000][9702] runChild():581 Received error message from the child process before it has been executed\n" +
				"[E][2026-12-01T02:01:33+0000][9702] standaloneMode():299 Couldn't launch the child process\n" +
				"[I][2026-12-01T02:01:33+0000] pid=9703 ([STANDALONE MODE]) exited with status: 255, (PIDs left: 0)\n",
			wantInErr: []string{
				"exit status 255",
				"buildMountTree():480 Failed to mount mandatory point: '/mise/ruby'",
				"standaloneMode():299 Couldn't launch the child process",
			},
		},
		{
			name: "execve failure",
			logStr: "[E][2026-12-01T01:48:14+0000][1] newProc():262 execve('/bin/bash') failed: Not a directory\n" +
				"[E][2026-12-01T01:48:14+0000][2288] standaloneMode():299 Couldn't launch the child process\n" +
				"[I][2026-12-01T01:48:14+0000] pid=2289 ([STANDALONE MODE]) exited with status: 255, (PIDs left: 0)\n",
			wantInErr: []string{
				"exit status 255",
				"newProc():262 execve('/bin/bash') failed: Not a directory",
			},
		},
		{
			// nsjail fails before starting the child and logs no exit line.
			name:   "fatal argument error",
			logStr: "[F][2026-12-01T01:50:54+0000][3179] parseRLimitType():378 RLIMIT RLIMIT_AS (9) needs a numeric value or 'max'/'hard'/'def'/'soft'/'inf' value ('4096x' provided)\n",
			wantInErr: []string{
				"exit status 255",
				"parseRLimitType():378 RLIMIT RLIMIT_AS (9) needs a numeric value",
			},
		},
		{
			name:   "cgroup setup failure",
			logStr: "[E][2026-12-01T02:06:43+0000][19480] main():380 Couldn't setup parent cgroup (cgroupv2)\n",
			wantInErr: []string{
				"exit status 255",
				"main():380 Couldn't setup parent cgroup (cgroupv2)",
			},
		},
		{
			// Until nsjail has read the config that sets log_fd, it logs to
			// stderr, so the log pipe stays empty.
			name:   "unreadable config",
			logStr: "",
			stderr: "[W][2026-12-01T02:06:43+0000][19479] readFromFileToStr():184 Couldn't open file '/nonexistent.cfg': No such file or directory\n" +
				"[E][2026-12-01T02:06:43+0000][19479] parseFile():176 Couldn't read config file '/nonexistent.cfg'\n" +
				"[F][2026-12-01T02:06:43+0000][19479] parseArgs():574 Couldn't parse configuration from '/nonexistent.cfg' file\n",
			wantInErr: []string{
				"exit status 255",
				"parseFile():176 Couldn't read config file '/nonexistent.cfg'",
				"parseArgs():574 Couldn't parse configuration from '/nonexistent.cfg' file",
			},
		},
		{
			name:      "no error lines",
			logStr:    "",
			wantInErr: []string{"exit status 255", "no error lines in the nsjail log"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e := &execution{}
			e.stderrBuf.WriteString(tc.stderr)
			_, err := e.collectResult(waitErr, tc.logStr, 0)
			require.Error(t, err)
			for _, want := range tc.wantInErr {
				assert.Contains(t, err.Error(), want)
			}
			assert.NotContains(t, err.Error(), "[I]", "informational lines are not part of the reason")
			assert.NotContains(t, err.Error(), "[W]", "warnings are not part of the reason")
		})
	}
}

// Test_collectResult_programExits255 locks in that a program which itself
// exits 255 is still reported as a result, not as an nsjail failure.
func Test_collectResult_programExits255(t *testing.T) {
	t.Parallel()

	waitErr := exec.Command("/bin/sh", "-c", "exit 255").Run()
	require.Error(t, waitErr)

	e := &execution{}
	result, err := e.collectResult(waitErr, "[I][2026-12-01T02:00:28+0000] pid=4955 ([STANDALONE MODE]) exited with status: 255, (PIDs left: 0)\n", 0)
	require.NoError(t, err)
	assert.Equal(t, 255, result.ExitCode)
	assert.Equal(t, StatusOK, result.Status)
	assert.Nil(t, result.Signal)
}
