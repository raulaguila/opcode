package shell

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/raulaguila/opcode/internal/config"
)

// Buffer bounds memory while retaining both the beginning and end of output.
type Buffer struct {
	mu         sync.Mutex
	head, tail []byte
	total      int
	Limit      int
}

func (b *Buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(p)
	b.total += n
	limit := b.Limit
	if limit <= 0 {
		limit = 30000
	}
	half := limit / 2
	if len(b.head) < half {
		take := min(half-len(b.head), len(p))
		b.head = append(b.head, p[:take]...)
		p = p[take:]
	}
	if len(p) >= half {
		b.tail = append(b.tail[:0], p[len(p)-half:]...)
	} else {
		b.tail = append(b.tail, p...)
		if len(b.tail) > half {
			b.tail = b.tail[len(b.tail)-half:]
		}
	}
	return n, nil
}
func (b *Buffer) Snapshot() (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	truncated := b.total > len(b.head)+len(b.tail)
	text := string(b.head)
	if truncated {
		text += "\n... output truncated ...\n"
	}
	return text + string(b.tail), truncated
}

// Environment intentionally omits credentials, proxy settings, startup hooks
// and user HOME. Only explicit user-global envAllow entries can add variables.
func Environment() []string {
	allowed := []string{"PATH", "LANG", "LC_ALL", "TERM", "TZ", "SYSTEMROOT", "WINDIR", "PATHEXT", "COMSPEC"}
	if cfg := config.Get(); cfg != nil {
		allowed = append(allowed, cfg.Security.EnvAllow...)
	}
	values := map[string]string{"GOFLAGS": "-buildvcs=false -modcacherw", "GIT_TERMINAL_PROMPT": "0", "GIT_EDITOR": "true", "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": os.DevNull, "HOME": os.DevNull, "TMPDIR": os.TempDir(), "BASH_ENV": os.DevNull, "ENV": os.DevNull, "GOCACHE": filepath.Join(os.TempDir(), "opcode-command-go-build"), "GOMODCACHE": filepath.Join(os.TempDir(), "opcode-command-go-mod")}
	values["GOPATH"] = filepath.Join(os.TempDir(), "opcode-command-go-path")
	for _, name := range allowed {
		if name != "BASH_ENV" && name != "ENV" && name != "HOME" {
			if value, ok := os.LookupEnv(name); ok {
				values[name] = value
			}
		}
	}
	result := make([]string, 0, len(values))
	for key, value := range values {
		result = append(result, key+"="+value)
	}
	sort.Strings(result)
	return result
}

func Command(ctx context.Context, cwd, command string) (*exec.Cmd, error) {
	return commandProcess(ctx, cwd, command, false, false, false)
}
func GitCommand(ctx context.Context, cwd, command string) (*exec.Cmd, error) {
	return commandProcess(ctx, cwd, command, true, false, false)
}

// WorktreeCommand accepts only typed, bounded worktree mutations. Callers must
// obtain approval for these exact arguments before running the returned command.
// This capability is not available to arbitrary shell commands.
func WorktreeCommand(ctx context.Context, cwd string, args []string) (*exec.Cmd, error) {
	valid := len(args) == 5 && args[0] == "add" && args[1] == "--detach" && args[2] == "--" && args[4] == "HEAD"
	valid = valid || len(args) == 3 && args[0] == "remove" && args[1] == "--"
	if !valid {
		return nil, fmt.Errorf("only managed detached worktree add/remove are supported")
	}
	path := args[len(args)-1]
	if args[0] == "add" {
		path = args[3]
	}
	rel, err := filepath.Rel(filepath.Join(cwd, ".opcode-worktrees"), path)
	if err != nil || rel == "." || filepath.Dir(rel) != "." || strings.HasPrefix(rel, ".") || strings.ContainsAny(rel, "/\\\n\r") {
		return nil, fmt.Errorf("worktree path must be a named direct child of .opcode-worktrees")
	}
	argv := []string{"git", "--no-pager", "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "-c", "protocol.file.allow=never", "worktree"}
	argv = append(argv, args...)
	quoted := make([]string, len(argv))
	for i, arg := range argv {
		quoted[i] = "'" + strings.ReplaceAll(arg, "'", "'\\''") + "'"
	}
	return commandProcess(ctx, cwd, strings.Join(quoted, " "), false, false, true)
}

// PTYCommand retains the same sandbox and environment. The PTY starter creates
// a separate session with its own controlling terminal before executing it.
func PTYCommand(ctx context.Context, cwd, command string) (*exec.Cmd, error) {
	return commandProcess(ctx, cwd, command, false, true, false)
}

// AlreadySandboxed says this process runs inside a command sandbox.
func AlreadySandboxed() bool {
	_, err := os.Lstat(sandboxMarker)
	return err == nil
}

// SandboxActive says commands here run confined; approval levels that free
// commands rest on it.
func SandboxActive() bool {
	cfg := config.Get()
	return cfg == nil || cfg.Security.Sandbox != "none" || AlreadySandboxed()
}

// SandboxProblem says why a command cannot start here, nil when one can. With
// a problem search runs in this process under the same path policy, and
// commands stay refused.
func SandboxProblem() error {
	cfg := config.Get()
	if cfg != nil && cfg.Security.Sandbox == "none" || AlreadySandboxed() {
		return nil
	}
	return sandboxStartError()
}

// RecheckSandbox forgets the last result, for a host fixed while opcode runs.
func RecheckSandbox() error {
	sandboxProbes.Clear()
	return SandboxProblem()
}

func sandboxStartError() error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("OS sandbox is unavailable; explicitly configure security.sandbox=none in user-global configuration to run without it")
	}
	binary, err := exec.LookPath("bwrap")
	if err != nil {
		return fmt.Errorf("bubblewrap is required by the execution policy")
	}
	if known, ok := sandboxProbes.Load(binary); ok {
		err, _ := known.(error)
		return err
	}
	err = probeSandbox(binary)
	sandboxProbes.Store(binary, err)
	return err
}

// sandboxProbes holds one result per bwrap binary for the life of the process.
var sandboxProbes sync.Map

func probeSandbox(binary string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	args := append([]string{"--die-with-parent", "--unshare-all"}, systemBinds()...)
	output, err := exec.CommandContext(ctx, binary, append(args, "--", "/bin/sh", "-c", ":")...).CombinedOutput()
	// A slow machine says nothing about the sandbox; let the real command decide.
	if err == nil || ctx.Err() != nil {
		return nil
	}
	return fmt.Errorf("command not run: the sandbox cannot start on this machine (%s). Do not retry; file reading and search still work. %s", cmp.Or(strings.TrimSpace(string(output)), err.Error()), sandboxHint("/"))
}

// sandboxHint names the host setting that blocks user namespaces, read from
// root so a test can stand in for /proc.
func sandboxHint(root string) string {
	setting := func(path string) string {
		data, _ := os.ReadFile(filepath.Join(root, "proc/sys", path))
		return strings.TrimSpace(string(data))
	}
	const off = " Only if you accept running commands without isolation, set security.sandbox to none in the global configuration. Restart opcode afterwards."
	exists := func(path string) bool {
		_, err := os.Stat(filepath.Join(root, path))
		return err == nil
	}
	switch {
	case exists(".dockerenv"), exists("run/.containerenv"):
		return "This is a container, and its runtime blocks user namespaces: allow them in the container's security profile." + off
	case setting("kernel/apparmor_restrict_unprivileged_userns") == "1":
		return "AppArmor restricts user namespaces and has no profile for this bwrap. An administrator can add one: sudo apt install apparmor-profiles && sudo cp /usr/share/apparmor/extra-profiles/bwrap-userns-restrict /etc/apparmor.d/ && sudo systemctl reload apparmor (it covers /usr/bin/bwrap only)." + off
	case setting("user/max_user_namespaces") == "0":
		return "User namespaces are off. An administrator can enable them: sudo sysctl -w user.max_user_namespaces=15000, and keep it in /etc/sysctl.d/." + off
	case setting("kernel/unprivileged_userns_clone") == "0":
		return "User namespaces are off. An administrator can enable them: sudo sysctl -w kernel.unprivileged_userns_clone=1, and keep it in /etc/sysctl.d/." + off
	case exists("sys/fs/selinux/enforce"):
		return "SELinux may be denying user namespaces: an administrator can check with ausearch -m avc -ts recent." + off
	}
	return "A host security policy denies user namespaces: ask an administrator." + off
}

func commandProcess(ctx context.Context, cwd, command string, readGit, interactive, writeGit bool) (*exec.Cmd, error) {
	cfg := config.Get()
	path := "/bin/bash"
	args := []string{}
	sandbox := "bubblewrap"
	if cfg != nil {
		if cfg.Shell.Path != "" {
			path = cfg.Shell.Path
		}
		if len(cfg.Shell.Args) > 0 {
			args = append([]string{}, cfg.Shell.Args...)
		}
		sandbox = cfg.Security.Sandbox
	}
	args = append(args, "-c", command)
	// A command inside the sandbox stays confined by it; namespaces rarely nest.
	if on, set := ctx.Value(commandSandboxKey{}).(bool); AlreadySandboxed() || set && !on {
		sandbox = "none"
	}
	cache, err := processCommandCache(ctx, cwd, readGit || writeGit)
	if err != nil {
		return nil, err
	}
	var cmd *exec.Cmd
	if sandbox == "none" {
		cmd = exec.CommandContext(ctx, path, args...)
	} else {
		var err error
		cmd, err = sandboxCommand(ctx, cwd, path, args, cfg, readGit, interactive, writeGit, cache)
		if err != nil {
			return nil, err
		}
	}
	cmd.Dir = cwd
	cmd.Env = Environment()
	if ctx.Value(delegatedLimitsKey{}) == true || os.Getenv("OPCODE_DELEGATED_WORKER") == "1" {
		cmd.Env = append(cmd.Env, "PYTHONDONTWRITEBYTECODE=1")
	}
	if sandbox != "none" {
		cmd.Env = append(slices.DeleteFunc(cmd.Env, func(entry string) bool { return strings.HasPrefix(entry, "HOME=") }), "HOME="+sandboxHome)
	}
	if cache != "" {
		if sandbox != "none" {
			cache = sandboxCachePath
		}
		cmd.Env = commandCacheEnvironment(cmd.Env, cache)
		if sandbox != "none" {
			cmd.Env = append(cmd.Env, goProxyEnvironment(cfg, NetworkEnabled(ctx) || len(egressDomains(cfg)) > 0)...)
			cmd.Env = append(cmd.Env, registryEnvironment(cfg)...)
		}
	}
	configureProcess(cmd)
	return cmd, nil
}

// projectConfig says a .config belongs to the project. Only the home's own
// holds other tools' tokens; one in a repository, or a project kept under
// ~/.config, is ordinary source.
func projectConfig(path string) bool {
	cfg := config.Get()
	home, err := os.UserHomeDir()
	if cfg == nil || cfg.WorkingDir == "" || err != nil || !pathWithin(cfg.WorkingDir, path) {
		return false
	}
	shared := filepath.Join(home, ".config")
	return !pathWithin(shared, path) || pathWithin(shared, cfg.WorkingDir)
}

func pathWithin(base, path string) bool {
	relative, err := filepath.Rel(base, path)
	return err == nil && filepath.IsLocal(relative)
}

func SensitivePath(path string) bool {
	if authStorageContains(path) {
		return true
	}
	if config.LegacySensitivePath(path) {
		return true
	}
	for part := range strings.SplitSeq(filepath.ToSlash(path), "/") {
		lower := strings.ToLower(part)
		if lower == ".git" || lower == ".ssh" || lower == ".aws" || lower == ".gnupg" || lower == ".azure" || lower == ".kube" || lower == ".docker" || lower == ".opcode" || lower == ".config" && !projectConfig(path) {
			return true
		}
	}
	base := strings.ToLower(filepath.Base(path))
	if base == ".envrc" || base == "auth.json" || base == "secrets.json" || base == "secrets.yaml" || base == "secrets.yml" || strings.HasSuffix(base, ".keystore") {
		return true
	}
	if base == ".env" || strings.HasPrefix(base, ".env.") || base == "integration.json" || base == "integration.local.json" || base == ".opcode-integration.json" || base == ".opcode.json" || base == "opcode.json" || base == "credentials" || base == "credentials.json" || base == "application_default_credentials.json" || base == "id_rsa" || base == "id_ed25519" || base == "id_ecdsa" || base == "id_dsa" || base == ".netrc" || base == ".git-credentials" || base == ".pgpass" || base == ".npmrc" || base == ".pypirc" || strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") || strings.HasSuffix(base, ".p12") || strings.HasSuffix(base, ".pfx") {
		return true
	}
	if cfg := config.Get(); cfg != nil {
		return privateDataContains(cfg, path) || deniedPathPattern(cfg.Security.DenyPaths, path, base)
	}
	return false
}

type delegatedLimitsKey struct{}

func WithDelegatedLimits(ctx context.Context) context.Context {
	return context.WithValue(ctx, delegatedLimitsKey{}, true)
}

func sandboxCommand(ctx context.Context, cwd, path string, args []string, cfg *config.Config, readGit, interactive, writeGit bool, cache string) (*exec.Cmd, error) {
	if err := sandboxStartError(); err != nil {
		return nil, err
	}
	binary, err := exec.LookPath("bwrap")
	if err != nil {
		return nil, err
	}
	wrapped := []string{"--die-with-parent", "--unshare-all"}
	if !interactive {
		wrapped = append(wrapped, "--new-session")
	}
	if NetworkEnabled(ctx) {
		wrapped = append(wrapped, "--share-net")
	}
	wrapped = append(wrapped, systemBinds()...)
	wrapped = append(wrapped, sandboxProc, "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--dir", sandboxHome, "--ro-bind", os.DevNull, sandboxMarker, "--dir", "/etc")
	// Debian's alternatives hold awk, which and others as links under /etc.
	for _, entry := range []string{"/etc/alternatives", "/etc/ssl/certs", "/etc/resolv.conf", "/etc/hosts", "/etc/nsswitch.conf"} {
		if _, err := os.Stat(entry); err == nil {
			wrapped = append(wrapped, "--ro-bind", entry, entry)
		}
	}
	wrapped, err = appendSandboxReadOnlyPaths(wrapped, cfg)
	if err != nil {
		return nil, err
	}
	workspaceBind := "--bind"
	if readGit && !writeGit {
		workspaceBind = "--ro-bind"
	}
	wrapped = append(wrapped, workspaceBind, cwd, cwd, "--chdir", cwd)
	// Hide credential files inside the otherwise writable workspace, too.
	masks, err := credentialMasks(cwd, readGit, writeGit, cfg)
	if err != nil {
		return nil, fmt.Errorf("cannot inspect sandbox credential masks: %w", err)
	}
	wrapped = append(wrapped, masks...)
	wrapped, err = appendCommandCache(wrapped, cache, cfg)
	if err != nil {
		return nil, err
	}
	if cache != "" && !NetworkEnabled(ctx) {
		wrapped, path, args = appendEgress(wrapped, path, args, cfg)
	}
	wrapped = append(wrapped, "--")
	if ctx.Value(delegatedLimitsKey{}) == true || os.Getenv("OPCODE_DELEGATED_WORKER") == "1" {
		wrapped = append(wrapped, "/usr/bin/prlimit", "--cpu=120", "--as=4294967296", "--nproc=2048", "--fsize=134217728", "--core=0", "--")
	}
	wrapped = append(wrapped, path)
	wrapped = append(wrapped, args...)
	return exec.CommandContext(ctx, binary, wrapped...), nil

}

func systemBinds() []string {
	var binds []string
	for _, dir := range []string{"/usr", "/bin", "/lib", "/lib64"} {
		if _, err := os.Stat(dir); err == nil {
			binds = append(binds, "--ro-bind", dir, dir)
		}
	}
	return binds
}

// sandboxHome is empty and vanishes with the command, so tools that need a
// home work without seeing the user's. Creating sandboxMarker on the host
// takes root, so a project cannot fake it to skip the sandbox.
const (
	sandboxHome   = "/tmp/opcode-home"
	sandboxMarker = "/.opcode-sandbox"
)

// maskInspectionLimit bounds the first walk of a workspace; later commands
// reuse its result while no inspected directory changes.
const (
	maskInspectionLimit = 1_000_000
	maskCacheLimit      = 64
)

// Credential masks per workspace. A cached walk is reused only while every
// directory it entered keeps its mtime: creating, deleting or renaming an entry
// changes its parent's mtime, so a new credential file forces a fresh walk.
var (
	maskCacheMu sync.Mutex
	maskCache   = map[string]cachedMasks{}
)

type cachedMasks struct {
	key  string
	args []string
	dirs map[string]time.Time
}

func credentialMasks(cwd string, readGit, writeGit bool, cfg *config.Config) ([]string, error) {
	return credentialMasksAt(cwd, cwd, readGit, writeGit, cfg)
}

func credentialMasksAt(cwd, destination string, readGit, writeGit bool, cfg *config.Config) ([]string, error) {
	key := fmt.Sprint(readGit, writeGit) + "\x00" + destination
	if directory, err := config.AuthDirectory(); err == nil {
		key += "\x00" + directory
	}
	if cfg != nil {
		key += fmt.Sprintf("\x00%s\x00%s\x00%q", cfg.WorkingDir, cfg.Data.Directory, cfg.Security.DenyPaths)
	}
	maskCacheMu.Lock()
	cached, ok := maskCache[cwd]
	maskCacheMu.Unlock()
	if ok && cached.key == key && cached.unchanged() {
		return cached.args, nil
	}
	started := time.Now()
	masks := sandboxCredentialMasks{cwd: cwd, destination: destination, readGit: readGit, writeGit: writeGit, dirs: map[string]time.Time{}}
	if err := filepath.WalkDir(cwd, masks.visit); err != nil {
		return nil, err
	}
	// Like racy-git: an mtime this close to the walk may hide a later change
	// within the filesystem's timestamp resolution, so such a walk is not reused.
	stable := true
	for _, modified := range masks.dirs {
		if !modified.Before(started.Add(-2 * time.Second)) {
			stable = false
			break
		}
	}
	maskCacheMu.Lock()
	if stable {
		if len(maskCache) >= maskCacheLimit {
			clear(maskCache) // a walk rebuilds any entry that was still in use
		}
		maskCache[cwd] = cachedMasks{key: key, args: masks.args, dirs: masks.dirs}
	} else {
		delete(maskCache, cwd)
	}
	maskCacheMu.Unlock()
	return masks.args, nil
}

func (c cachedMasks) unchanged() bool {
	for dir, modified := range c.dirs {
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || !info.ModTime().Equal(modified) {
			return false
		}
	}
	return true
}

type sandboxCredentialMasks struct {
	cwd               string
	destination       string
	readGit, writeGit bool
	inspected         int
	args              []string
	dirs              map[string]time.Time
}

// recordDir notes a directory the walk enters, for cache validation.
func (m *sandboxCredentialMasks) recordDir(name string, d os.DirEntry) error {
	if m.dirs == nil || !d.IsDir() {
		return nil
	}
	info, err := d.Info()
	if err != nil {
		return err
	}
	m.dirs[name] = info.ModTime()
	return nil
}

func (m *sandboxCredentialMasks) visit(name string, d os.DirEntry, err error) error {
	if err != nil {
		return err
	}
	m.inspected++
	if m.inspected > maskInspectionLimit {
		return fmt.Errorf("workspace exceeds sandbox inspection limit; choose a narrower working directory")
	}
	if name == m.cwd {
		return m.recordDir(name, d)
	}
	if strings.EqualFold(d.Name(), ".git") && (m.readGit || m.writeGit) && filepath.Dir(name) == m.cwd {
		return m.bindGit(name, d)
	}
	relative, err := filepath.Rel(m.cwd, name)
	if err != nil {
		return err
	}
	if parent := filepath.Dir(name); !d.IsDir() && d.Name() == "HEAD" && parent != m.cwd && bareRepository(parent) {
		if m.destination != "" {
			parent = filepath.Join(m.destination, filepath.Dir(relative))
		}
		m.args = append(m.args, "--tmpfs", parent)
		return filepath.SkipDir // skips the rest of the repository
	}
	// Downloaded modules and build output hold no user secrets, but packages
	// called credentials and test keys: masking them breaks builds.
	if m.destination != m.cwd && (relative == "build" || relative == filepath.Join("path", "pkg", "mod")) {
		return filepath.SkipDir
	}
	target := name
	if m.destination != "" {
		target = filepath.Join(m.destination, relative)
	}
	if !SensitivePath(target) {
		return m.recordDir(name, d)
	}
	if d.IsDir() {
		m.args = append(m.args, "--tmpfs", target)
		return filepath.SkipDir
	}
	m.args = append(m.args, "--ro-bind", os.DevNull, target)
	return nil
}
func (m *sandboxCredentialMasks) bindGit(name string, d os.DirEntry) error {
	bind := "--ro-bind"
	if m.writeGit {
		bind = "--bind"
	}
	m.args = append(m.args, bind, name, name)
	if d.IsDir() {
		return filepath.SkipDir
	}
	return nil
}

func authStorageContains(path string) bool {
	if directory, err := config.AuthDirectory(); err == nil {
		candidate, _ := filepath.Abs(path)
		if pathWithin(directory, candidate) {
			return true
		}
	}
	return false
}

func privateDataContains(cfg *config.Config, path string) bool {
	if cfg.Data.Directory != "" {
		directory := cfg.Data.Directory
		if !filepath.IsAbs(directory) {
			directory = filepath.Join(config.WorkingDirectory(), directory)
		}
		candidate := path
		if !filepath.IsAbs(candidate) {
			candidate = filepath.Join(config.WorkingDirectory(), candidate)
		}
		if pathWithin(directory, candidate) {
			return true
		}
	}
	return false
}

func deniedPathPattern(patterns []string, path, base string) bool {
	for _, pattern := range patterns {
		if matched, _ := filepath.Match(pattern, path); matched {
			return true
		}
		if matched, _ := filepath.Match(pattern, base); matched {
			return true
		}
	}
	return false
}

// hostToolDirectories are the bin folders in PATH the sandbox does not have, like
// ~/go/bin: a tool the user installed should run there too. Only a folder named
// bin, so a PATH holding home or the project exposes nothing else.
func hostToolDirectories() []string {
	var directories []string
	for _, entry := range filepath.SplitList(os.Getenv("PATH")) {
		info, err := os.Stat(entry)
		system := slices.ContainsFunc([]string{"/usr", "/bin", "/lib", "/lib64"}, func(root string) bool {
			return entry == root || strings.HasPrefix(entry, root+"/")
		})
		if err == nil && info.IsDir() && !system && filepath.IsAbs(entry) && filepath.Base(entry) == "bin" && !SensitivePath(entry) {
			directories = append(directories, entry)
		}
	}
	return directories
}

func appendSandboxReadOnlyPaths(wrapped []string, cfg *config.Config) ([]string, error) {
	for _, entry := range hostToolDirectories() {
		wrapped = append(wrapped, "--ro-bind", entry, entry)
	}
	if cfg != nil {
		for _, entry := range cfg.Security.ReadOnlyPaths {
			if !filepath.IsAbs(entry) {
				return nil, fmt.Errorf("security.readOnlyPaths requires absolute paths")
			}
			wrapped = append(wrapped, "--ro-bind", entry, entry)
		}
	}
	return wrapped, nil
}

// SandboxGitDirs lists the Git directories the sandbox hides under cwd, or nil
// when commands there run without the sandbox.
func SandboxGitDirs(ctx context.Context, cwd string) map[string]bool {
	if !SandboxActive() || AlreadySandboxed() || SandboxSkipped(ctx) {
		return nil
	}
	args, err := credentialMasks(cwd, false, false, config.Get())
	if err != nil {
		return nil
	}
	dirs := map[string]bool{}
	for i, arg := range args {
		if (arg == "--tmpfs" || arg == os.DevNull) && i+1 < len(args) && (strings.EqualFold(filepath.Base(args[i+1]), ".git") || bareRepository(args[i+1])) {
			dirs[args[i+1]] = true
		}
	}
	return dirs
}

// bareRepository says dir holds HEAD, objects and refs: Git opens it as a
// repository, with its config and hooks, whatever its name.
func bareRepository(dir string) bool {
	if info, err := os.Lstat(filepath.Join(dir, "HEAD")); err != nil || !info.Mode().IsRegular() {
		return false
	}
	for _, sub := range []string{"objects", "refs"} {
		if info, err := os.Lstat(filepath.Join(dir, sub)); err != nil || !info.IsDir() {
			return false
		}
	}
	return true
}

// BlockCreatedGitDirs moves aside Git directories a sandboxed command created.
// Their config (hooks, fsmonitor) would run on the host at the user's next git
// command, outside the sandbox. Moving keeps the content for the user to check.
func BlockCreatedGitDirs(ctx context.Context, cwd string, before map[string]bool) []string {
	if before == nil {
		return nil
	}
	var moved []string
	for dir := range SandboxGitDirs(ctx, cwd) {
		if before[dir] {
			continue
		}
		target := dir + ".opcode-blocked"
		if err := os.Rename(dir, target); err == nil {
			// Without HEAD, Git no longer opens the renamed directory as a bare repository.
			if bareRepository(target) {
				os.Rename(filepath.Join(target, "HEAD"), filepath.Join(target, "HEAD.opcode-blocked"))
			}
			moved = append(moved, target)
		}
	}
	slices.Sort(moved)
	return moved
}
