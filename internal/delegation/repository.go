package delegation

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/llm/tools/shell"
)

func allowed(path string) bool {
	return filepath.IsLocal(path) && path != "." && filepath.Clean(path) == path && utf8.ValidString(path) && !strings.ContainsAny(path, "\r\n\x00\\") && !shell.SensitivePath(path)
}

// Management commands run on the host, so refuse repository-local checkout
// and staging filters before processing a task's files.
func checkGitConfig(ctx context.Context, dir string) error {
	names, err := git(ctx, dir, "config", "--null", "--name-only", "--list")
	if err != nil {
		return err
	}
	for key := range strings.SplitSeq(names, "\x00") {
		if strings.HasPrefix(key, "filter.") {
			return fmt.Errorf("delegation requires a clone without Git filters")
		}
	}
	return nil
}

// Only repository administrators choose remotes. Local inspection never runs
// hooks, external diff programs or user-wide Git configuration.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	return gitInput(ctx, dir, "", "", args...)
}

func gitInput(ctx context.Context, dir, index, input string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"--literal-pathspecs", "-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false", "-c", "protocol.ext.allow=never"}, args...)...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "LC_ALL=C", "GIT_AUTHOR_NAME=Opcode", "GIT_AUTHOR_EMAIL=opcode@localhost", "GIT_COMMITTER_NAME=Opcode", "GIT_COMMITTER_EMAIL=opcode@localhost"}
	cmd.Stdin = strings.NewReader(input)
	if index != "" {
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+index, "GIT_AUTHOR_DATE=2000-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2000-01-01T00:00:00Z")
	}
	if args[0] == "push" {
		cmd.Env = append(cmd.Env, "HOME="+os.Getenv("HOME"), "SSH_AUTH_SOCK="+os.Getenv("SSH_AUTH_SOCK"))
	}
	var out limited
	out.max = 8 << 20
	cmd.Stdout = &out
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Run(); err != nil || out.overflow {
		return "", fmt.Errorf("git %s failed or exceeded the output limit", args[0])
	}
	return out.buf.String(), nil
}

type limited struct {
	buf      bytes.Buffer
	max      int
	overflow bool
}

func (b *limited) Write(p []byte) (int, error) {
	n := min(len(p), b.max-b.buf.Len())
	if n < len(p) {
		b.overflow = true
	}
	b.buf.Write(p[:n])
	return len(p), nil
}

func head(ctx context.Context, dir string) (string, error) {
	root, err := git(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil || strings.TrimSuffix(root, "\n") != dir {
		return "", fmt.Errorf("project root must be a Git working tree")
	}
	sha, err := git(ctx, dir, "rev-parse", "--verify", "HEAD")
	return strings.TrimSpace(sha), err
}
func (d *Service) source(ctx context.Context, project, id, pinned string) (string, string, error) {
	p, ok := d.cfg.Projects[project]
	if !ok {
		return "", "", fmt.Errorf("unknown project")
	}
	if pinned != "" {
		if id != "" || !d.snapshots.authorized(project, pinned) {
			return "", "", fmt.Errorf("snapshot unavailable; inspect the project again")
		}
		return p.Root, pinned, nil
	}
	if id == "" {
		sha, err := projectBase(ctx, p)
		if err == nil {
			d.snapshots.remember(project, sha, nil)
		}
		return p.Root, sha, err
	}
	d.mu.Lock()
	t, found := d.tasks[id]
	d.mu.Unlock()
	if !found || t.Project != project || !oidPattern.MatchString(t.Revision) {
		return "", "", fmt.Errorf("task snapshot unavailable")
	}
	return p.Root, t.Revision, nil
}

func (d *Service) inspect(ctx context.Context, a pageArg) (any, error) {
	dir, base, err := d.source(ctx, a.Project, a.ID, a.Base)
	if err != nil {
		return nil, err
	}
	rules, err := readExclusions(dir)
	if err != nil {
		return nil, err
	}
	paths := d.snapshots.files(a.Project, base)
	if paths == nil {
		raw, err := git(ctx, dir, "ls-tree", "-rz", base)
		if err != nil {
			return nil, err
		}
		paths = []string{}
		for item := range strings.SplitSeq(raw, "\x00") {
			meta, path, _ := strings.Cut(item, "\t")
			if strings.HasPrefix(meta, "100") && allowed(path) && path != ".opcodeignore" {
				paths = append(paths, path)
			}
		}
		if a.ID == "" {
			d.snapshots.remember(a.Project, base, paths)
		}
	}
	if len(rules.patterns) > 0 {
		paths = slices.DeleteFunc(slices.Clone(paths), func(path string) bool { return !rules.visible(path) })
	}
	if a.Offset < 0 || a.Offset > len(paths) {
		return nil, fmt.Errorf("invalid offset")
	}
	end := min(a.Offset+200, len(paths))
	out := map[string]any{"include_local": d.cfg.Projects[a.Project].IncludeLocal, "base": base, "files": paths[a.Offset:end], "total": len(paths)}
	if end < len(paths) {
		out["next_offset"] = end
	}
	return out, nil
}

func (d *Service) read(ctx context.Context, a fileArg) (any, error) {
	p, ok := d.cfg.Projects[a.Project]
	if !ok {
		return nil, fmt.Errorf("unknown project")
	}
	rules, e := readExclusions(p.Root)
	if e != nil || !rules.visible(a.Path) {
		return nil, fmt.Errorf("invalid or private path")
	}
	dir, base, err := d.source(ctx, a.Project, a.ID, a.Base)
	if err != nil {
		return nil, err
	}
	item, err := git(ctx, dir, "ls-tree", "-z", base, "--", a.Path)
	if err != nil || !strings.HasPrefix(item, "100") {
		return nil, fmt.Errorf("not a regular tracked file")
	}
	data, err := git(ctx, dir, "cat-file", "blob", base+":"+a.Path)
	if err != nil || !utf8.ValidString(data) || strings.ContainsRune(data, 0) {
		return nil, fmt.Errorf("file unavailable, binary or too large")
	}
	page, err := textPage(tools.RedactCredentials(data), a.Offset)
	if err == nil {
		page["base"] = base
	}
	return page, err
}

func (d *Service) diff(ctx context.Context, a diffArg) (any, error) {
	t, err := d.get(a.ID)
	if err != nil || t.Revision == "" {
		return nil, fmt.Errorf("no revision to review")
	}
	if err := t.checkPaths(d.cfg.Projects[t.Project], t.Files); err != nil {
		return nil, err
	}
	if a.FromRound != 0 {
		old, err := d.history(t, a.FromRound)
		if err != nil || !oidPattern.MatchString(old.Revision) {
			return nil, fmt.Errorf("previous revision unavailable")
		}
		t.Request.Base = old.Revision
	}
	return d.diffPage(ctx, t, a.Offset)
}

// The worker must review its in-memory revision before it becomes visible
// to other clients. Looking it up by ID here would read the previous round.
func (d *Service) diffPage(ctx context.Context, t Task, offset int) (map[string]any, error) {
	data, err := git(ctx, d.cfg.Projects[t.Project].Root, "diff", "--no-ext-diff", "--no-textconv", t.Request.Base, t.Revision, "--")
	if err != nil {
		return nil, err
	}
	page, err := textPage(tools.RedactCredentials(data), offset)
	if err == nil {
		page["revision"] = t.Revision
		page["base"] = t.Request.Base
	}
	return page, err
}

func (d *Service) checkout(ctx context.Context, t Task) error {
	if t.Round != 1 || t.Revision != "" {
		return nil
	}
	root := d.cfg.Projects[t.Project].Root
	if err := checkGitConfig(ctx, root); err != nil {
		return err
	}
	r, err := t.rules(d.cfg.Projects[t.Project])
	if err != nil {
		return err
	}
	if _, err = git(ctx, root, "worktree", "add", "--detach", "--no-checkout", d.tree(t.ID), t.Request.Base); err != nil {
		return err
	}
	return prepareIndex(ctx, d.tree(t.ID), t.Request.Base, r)
}

// Refuse private and oversized files before Git writes their contents to the
// shared object database. Validate the resulting tree separately below.
func inspectEdits(ctx context.Context, dir string, r exclusions, p Project) error {
	if err := checkGitConfig(ctx, dir); err != nil {
		return err
	}
	if err := auditWorkspace(dir, r); err != nil {
		return err
	}
	raw, err := git(ctx, dir, "status", "--porcelain=v1", "--no-renames", "--untracked-files=all", "-z")
	if err != nil {
		return err
	}
	var bytes int64
	count := 0
	for item := range strings.SplitSeq(raw, "\x00") {
		if item == "" {
			continue
		}
		count++
		if len(item) <= 3 || count > 500 || len(item) > 503 || !r.visible(item[3:]) || p.protected(item[3:]) {
			return fmt.Errorf("private path or file count/length limit exceeded")
		}
		info, err := os.Lstat(filepath.Join(dir, item[3:]))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() || info.Size() > 8<<20 {
			return fmt.Errorf("only regular files up to 8 MiB are allowed")
		}
		if info.Size() > 0 {
			data, err := os.ReadFile(filepath.Join(dir, item[3:]))
			if err != nil || containsSecret(string(data)) {
				return fmt.Errorf("unreadable file or possible credential in change")
			}
		}
		bytes += info.Size()
		if bytes > 64<<20 {
			return fmt.Errorf("changed files exceed 64 MiB")
		}
	}
	return nil
}

// This index is private to the detached worktree. Never stage the host checkout.
func (d *Service) snapshot(ctx context.Context, t Task) (string, []string, error) {
	dir := d.tree(t.ID)
	sha, err := head(ctx, dir)
	if err != nil || sha != t.Request.Base {
		return "", nil, fmt.Errorf("worktree HEAD changed")
	}
	p := d.cfg.Projects[t.Project]
	rules, err := t.rules(p)
	if err != nil {
		return "", nil, err
	}
	if err := inspectEdits(ctx, dir, rules, p); err != nil {
		return "", nil, err
	}
	if _, err := git(ctx, dir, "add", "-A", "--", "."); err != nil {
		return "", nil, err
	}
	tree, err := git(ctx, dir, "write-tree")
	if err != nil {
		return "", nil, err
	}
	rev, files, err := validateTree(ctx, dir, sha, strings.TrimSpace(tree))
	if err == nil {
		err = t.checkPaths(p, files)
	}
	return rev, files, err
}

func validateTree(ctx context.Context, dir, sha, tree string) (string, []string, error) {
	raw, err := git(ctx, dir, "diff", "--name-only", "--no-renames", "-z", sha, tree, "--")
	if err != nil {
		return "", nil, err
	}
	var files []string
	for path := range strings.SplitSeq(raw, "\x00") {
		if path == "" {
			continue
		}
		if !allowed(path) || len(files) >= 500 || len(path) > 500 {
			return "", nil, fmt.Errorf("private path or file count/length limit exceeded")
		}
		files = append(files, path)
	}
	// Reject changed links, submodules, binary files and diffs we cannot deliver.
	for _, flag := range []string{"--raw", "--numstat"} {
		data, err := git(ctx, dir, "diff", "--no-renames", "--no-ext-diff", "--no-textconv", flag, sha, tree, "--")
		if err != nil {
			return "", nil, err
		}
		for line := range strings.SplitSeq(data, "\n") {
			if strings.HasPrefix(line, "-\t-") || flag == "--raw" && len(line) > 14 && !slices.Contains([]string{"100644", "100755", "000000"}, line[8:14]) {
				return "", nil, fmt.Errorf("only regular text file changes can be published")
			}
		}
	}
	diff, err := git(ctx, dir, "diff", "--no-ext-diff", "--no-textconv", sha, tree, "--")
	if err != nil || !utf8.ValidString(diff) {
		return "", nil, fmt.Errorf("review diff unavailable or oversized")
	}
	return tree, files, nil
}
