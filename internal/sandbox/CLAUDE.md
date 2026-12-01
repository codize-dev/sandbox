# internal/sandbox

Core sandbox execution engine, split across four files:

- **sandbox.go** — `Runner` orchestrates the full execution lifecycle: applies default files, runs compilation (if needed) and execution steps, and collects results.
- **runtime.go** — `Runtime` interface and concrete implementations for each supported language. `CompiledRuntime` extends it for languages requiring a build step. Defines `Rlimits` (per-process resource limits via nsjail `--rlimit_*`), `Cgroups` (cgroup-based limits via `--cgroup_pids_max`, `--cgroup_mem_max`, `--cgroup_mem_swap_max`, `--cgroup_cpu_ms_per_sec`), and `Limits` (combines both).
- **execution.go** — Handles a single nsjail invocation: loads the static nsjail config file, assembles per-invocation CLI arguments, manages pipes (stdout, stderr, nsjail log), drains output via `poll(2)`, and enforces limits. Reads the nsjail log to tell a timeout, a signal kill and nsjail's own failure (it could not set up the jail or launch the program) apart; nsjail's own failure is returned as an error, never as the program's exit code.
- **selfcheck.go** — `Runner.SelfCheck` runs a one-line bash script through nsjail at server startup; `serve` refuses to start when it fails, so a host where nsjail cannot run programs never takes traffic.
- **configs/nsjail.cfg** — Static protobuf-format nsjail configuration loaded via `-C /etc/nsjail/nsjail.cfg`. Defines execution mode (`ONCE`), Seccomp-BPF policy file reference, logging (`log_fd: 3`), working directory, static rlimits, and filesystem mounts (system libraries, device nodes, tmpfs, procfs, symlinks). Per-invocation settings (runtime bind mounts, resource limits, timeout, env vars) are passed as CLI flags.
- **configs/seccomp.kafel** — Seccomp-BPF syscall filtering policy written in Kafel. Uses a blacklist approach (DEFAULT ALLOW) blocking dangerous syscalls (io_uring, bpf, userfaultfd, mount, ptrace, etc.) as a defense-in-depth layer. Referenced from nsjail.cfg via `seccomp_policy_file` and copied to `/etc/nsjail/seccomp.kafel` in Docker.
- **defaults/go/** — Embedded `go.mod.tmpl` and `go.sum.tmpl` templates applied as default files for Go runtime execution.
- **defaults/node/** — Embedded `package.json` and `package-lock.json` applied as default files for Node runtime execution. Pins the default packages (currently `lodash`) pre-installed at `/mise/node-modules/node_modules` (bind-mounted read-only into `/sandbox/node_modules` during the run step). Regenerate the lockfile with `npm install --package-lock-only`; never edit by hand.
- **defaults/node-typescript/** — Embedded `package.json`, `package-lock.json`, and `tsconfig.json` applied as default files for Node-TypeScript runtime execution. Beyond `typescript` and `@types/node`, ships the default packages (currently `lodash` plus its `@types/lodash` declarations) pre-installed at `/mise/ts-node-modules/node_modules`, bind-mounted read-only into `/sandbox/node_modules` on both the compile step (so `tsc` resolves the types) and the run step (so the compiled JS resolves `require()`). Regenerate the lockfile with `npm install --package-lock-only`; never edit by hand.
- **defaults/ruby/** — Embedded `Gemfile` and `Gemfile.lock` applied as default files for Ruby runtime execution. The lockfile is generated via Bundler CLI (`bundle install` + `bundle lock --add-platform x86_64-linux aarch64-linux` + `bundle lock --add-checksums`); never edit by hand. The `CHECKSUMS` section pins each gem's SHA-256 so `bundle install` at Docker build time refuses to proceed if a fetched gem differs from the locked hash (supply-chain protection).

Go runtime rejects user-submitted `go.mod`, `go.sum`, and `main` files (HTTP 400) to enforce use of defaults and prevent overwriting the compiled binary.

Rust runtime rejects user-submitted `main` files (HTTP 400) to prevent overwriting the compiled binary.

Node runtime rejects user-submitted `package.json` and `package-lock.json` files (HTTP 400) to ensure consistency with the pre-installed `node_modules` bind mount (contains the default packages such as `lodash`).

Node-TypeScript runtime rejects user-submitted `package.json` and `package-lock.json` files (HTTP 400) to ensure consistency with the pre-installed `node_modules` bind mount.

Ruby runtime rejects user-submitted `Gemfile` and `Gemfile.lock` files (HTTP 400) to ensure consistency with the gem set pre-installed at `/mise/ruby-bundle` (bind-mounted read-only).
