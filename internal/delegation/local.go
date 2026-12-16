package delegation

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/raulaguila/opcode/internal/localstate"
)

// Snapshot the visible files against HEAD. The temporary index is never the
// user's index, and no branch is created. Fixed timestamps keep the same
// base across paginated reads and create_task retries.
func projectBase(ctx context.Context, p Project) (string, error) {
	base, err := head(ctx, p.Root)
	if err != nil || !p.IncludeLocal {
		return base, err
	}
	if err := checkGitConfig(ctx, p.Root); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "opcode-index-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	idx := filepath.Join(dir, "index")
	run := func(args ...string) (string, error) { return gitInput(ctx, p.Root, idx, "", args...) }
	if _, err = run("read-tree", base); err != nil {
		return "", err
	}
	// A HEAD-only index also captures staged additions whose working copy
	// was subsequently edited. Ignore untracked files excluded by Git.
	names, err := run("ls-files", "--modified", "--others", "--exclude-standard", "--deduplicate", "-z")
	if err != nil {
		return "", err
	}
	paths, err := localPaths(p.Root, names)
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return base, nil
	}
	_, err = gitInput(ctx, p.Root, idx, strings.Join(paths, "\x00")+"\x00", "add", "-A", "--pathspec-from-file=-", "--pathspec-file-nul")
	if err != nil {
		return "", err
	}
	tree, err := run("write-tree")
	if err != nil {
		return "", err
	}
	tree, files, err := validateTree(ctx, p.Root, base, strings.TrimSpace(tree))
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		return base, nil
	}
	commit, err := run("commit-tree", tree, "-p", base, "-m", "Opcode private local snapshot")
	return strings.TrimSpace(commit), err
}

func localPaths(root, names string) ([]string, error) {
	rules, err := readExclusions(root)
	if err != nil {
		return nil, err
	}
	var paths []string
	for name := range strings.SplitSeq(names, "\x00") {
		if name == "" || !rules.visible(name) {
			continue
		}
		if len(paths) >= 500 || len(name) > 500 {
			return nil, fmt.Errorf("local change limit exceeded")
		}
		path := filepath.Join(root, name)
		info, err := os.Lstat(path)
		if err == nil {
			if !info.Mode().IsRegular() || info.Size() > 8<<20 {
				return nil, fmt.Errorf("local changes must be regular text files up to 8 MiB")
			}
			data, err := os.ReadFile(path)
			if err != nil || !utf8.Valid(data) || strings.IndexByte(string(data), 0) >= 0 || containsSecret(string(data)) {
				return nil, fmt.Errorf("binary, unreadable or potentially secret local change")
			}
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("cannot inspect local change")
		}
		paths = append(paths, name)
	}
	return paths, nil
}

// ApplyLocal is deliberately unavailable to the MCP planner. Git checks all
// hunks before writing, and neither the user's index nor HEAD is advanced.
func ApplyLocal(ctx context.Context, c Config, id, revision string, preview bool) error {
	if !validID(id) || !oidPattern.MatchString(revision) {
		return fmt.Errorf("invalid task or tree")
	}
	var r record
	if err := localstate.Read(filepath.Join(c.State, id, "task.json"), 4<<20, &r); err != nil {
		return err
	}
	p, ok := c.Projects[r.Project]
	if !ok || p.Publish || !r.validMetadata(id) || !r.matches(p) || !r.verified(p, revision) {
		return fmt.Errorf("requires an unpublished task at its verified revision")
	}
	unlock, err := localstate.LockFile(filepath.Join(c.State, "apply-"+identity(p)))
	if err != nil {
		return err
	}
	defer unlock()
	if err := r.checkPaths(p, r.Files); err != nil {
		return err
	}
	if err := checkGitConfig(ctx, p.Root); err != nil {
		return err
	}
	current := p
	current.IncludeLocal = true
	base, err := projectBase(ctx, current)
	if err != nil || base != r.Request.Base {
		return fmt.Errorf("working directory changed since delegation; review and delegate again")
	}
	patch, err := git(ctx, p.Root, "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--no-color", "--src-prefix=a/", "--dst-prefix=b/", base, revision, "--")
	if err != nil || patch == "" {
		return fmt.Errorf("no applicable diff")
	}
	args := []string{"apply", "--whitespace=nowarn"}
	if preview {
		args = append(args, "--check")
	}
	_, err = gitInput(ctx, p.Root, "", patch, args...)
	return err
}
