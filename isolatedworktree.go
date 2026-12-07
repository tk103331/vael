package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	pathpkg "path"
	"path/filepath"
	"strings"
	"time"

	"vael/internal/core"
	"vael/internal/workspace"
)

// worktreeProjectDir is the folder that holds the worktrees of a project,
// named after the project with a short hash so two projects of the same
// name do not share a folder.
func worktreeProjectDir(root string) string {
	hash := sha256.Sum256([]byte(filepath.Clean(root)))
	return filepath.Base(root) + "-" + fmt.Sprintf("%x", hash[:4])
}

// defaultWorktreeBase is where worktrees are made without a choice: a
// hidden folder next to the project, so the repository's own folder stays
// clean.
func defaultWorktreeBase(root string) string {
	return filepath.Join(filepath.Dir(root), ".vael-worktrees", worktreeProjectDir(root))
}

// worktreeAdd is one `git worktree add`: a new branch, an existing one, or
// a detached checkout of a revision.
type worktreeAdd struct {
	Path, Branch, From string
	Existing, Detached bool
}

func addWorktree(ctx context.Context, backend *core.Client, root string, spec worktreeAdd) error {
	if backend == nil || root == "" {
		return fmt.Errorf("项目连接尚未就绪")
	}
	if spec.Path == "" {
		return fmt.Errorf("请输入 Worktree 位置")
	}
	args := []string{"worktree", "add"}
	from := strings.TrimSpace(spec.From)
	switch {
	case spec.Detached:
		if from == "" {
			from = "HEAD"
		}
		args = append(args, "--detach", spec.Path, from)
	case spec.Existing:
		if spec.Branch == "" {
			return fmt.Errorf("请输入要检出的分支")
		}
		args = append(args, spec.Path, spec.Branch)
	default:
		if spec.Branch == "" {
			return fmt.Errorf("请输入分支名称")
		}
		if _, err := backend.Git(ctx, root, "check-ref-format", "--branch", spec.Branch); err != nil {
			return fmt.Errorf("分支名称无效：%w", err)
		}
		args = append(args, "-b", spec.Branch, spec.Path)
		if from != "" && from != "HEAD" {
			args = append(args, from)
		}
	}
	if _, err := backend.Git(ctx, root, args...); err != nil {
		return err
	}
	return nil
}

func createAgentWorktree(ctx context.Context, backend *core.Client, root, chatID string) (string, string, string, error) {
	if backend == nil || root == "" {
		return "", "", "", fmt.Errorf("项目连接尚未就绪")
	}
	if _, err := backend.Git(ctx, root, "rev-parse", "--show-toplevel"); err != nil {
		return "", "", "", fmt.Errorf("隔离 worktree 需要 Git 仓库：%w", err)
	}
	head, err := backend.Git(ctx, root, "rev-parse", "HEAD")
	if err != nil {
		return "", "", "", fmt.Errorf("读取当前提交失败：%w", err)
	}
	base := strings.TrimSpace(head)
	baseDir := filepath.Join(filepath.Dir(root), ".vael-worktrees")
	if err := ensureWorktreeDirectory(ctx, backend, filepath.Dir(root), filepath.Base(baseDir)); err != nil {
		return "", "", "", err
	}
	if err := ensureWorktreeDirectory(ctx, backend, baseDir, worktreeProjectDir(root)); err != nil {
		return "", "", "", err
	}
	stamp := time.Now().UTC().Format("20060102-150405") + fmt.Sprintf("-%09d", time.Now().Nanosecond())
	id := strings.Trim(strings.ReplaceAll(chatID, " ", "-"), "-/")
	branch := "vael/" + id + "-" + stamp
	path := filepath.Join(baseDir, worktreeProjectDir(root), id+"-"+stamp)
	if err := addWorktree(ctx, backend, root, worktreeAdd{Path: path, Branch: branch}); err != nil {
		return "", "", "", fmt.Errorf("创建 Agent 隔离 worktree 失败：%w", err)
	}
	return path, branch, base, nil
}

func ensureWorktreeDirectory(ctx context.Context, backend *core.Client, parent, name string) error {
	path := filepath.Join(parent, name)
	if _, err := backend.Stat(ctx, path); err == nil {
		return nil
	}
	if err := backend.Create(ctx, parent, name, true); err != nil {
		if _, statErr := backend.Stat(ctx, path); statErr == nil {
			return nil
		}
		return err
	}
	return nil
}

// ensureHostDirectory makes a folder on the machine the project is on: the
// file system of this one, or the remote one the core runs in.
func (a *app) ensureHostDirectory(ctx context.Context, backend *core.Client, path string) error {
	if path == "" || path == "." || path == string(filepath.Separator) {
		return nil
	}
	if a.connection == nil {
		return os.MkdirAll(path, 0o755)
	}
	clean := pathpkg.Clean(path)
	if !strings.HasPrefix(clean, "/") {
		return fmt.Errorf("远程 Worktree 位置需要绝对路径")
	}
	current := "/"
	for _, part := range strings.Split(strings.TrimPrefix(clean, "/"), "/") {
		if part == "" {
			continue
		}
		next := pathpkg.Join(current, part)
		if _, err := backend.Stat(ctx, next); err == nil {
			current = next
			continue
		}
		if err := backend.Create(ctx, current, part, true); err != nil {
			if _, statErr := backend.Stat(ctx, next); statErr != nil {
				return err
			}
		}
		current = next
	}
	return nil
}

// worktreeDirName turns a branch or revision into a folder name.
func worktreeDirName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.ReplaceAll(name, "/", "-")
	name = strings.ReplaceAll(name, "\\", "-")
	name = strings.Trim(name, ".-")
	if name == "" {
		return "worktree"
	}
	return name
}

// unusedWorktreePath is the path a new worktree takes in a folder: the name
// itself when it is free, else the name with a number after it.
func (a *app) unusedWorktreePath(ctx context.Context, backend *core.Client, location, name string) string {
	location = filepath.Clean(location)
	path := filepath.Join(location, name)
	for i := 2; ; i++ {
		if _, err := backend.Stat(ctx, path); err != nil {
			return path
		}
		path = filepath.Join(location, fmt.Sprintf("%s-%d", name, i))
	}
}

// copyWorktreeIncludes copies the ignored files a .worktreeinclude lists
// into a new worktree, as the committed tree does not hold them.
func (a *app) copyWorktreeIncludes(ctx context.Context, backend *core.Client, root, target string) (int, error) {
	text, err := backend.Read(ctx, a.joinPath(root, ".worktreeinclude"))
	if err != nil {
		return 0, nil
	}
	patterns := workspace.WorktreeIncludes(text)
	if len(patterns) == 0 {
		return 0, nil
	}
	raw, err := backend.Git(ctx, root, "ls-files", "-z", "--others", "--ignored", "--exclude-standard")
	if err != nil {
		return 0, err
	}
	copied := 0
	for _, name := range strings.Split(raw, "\x00") {
		if name == "" || !filepath.IsLocal(filepath.FromSlash(name)) {
			continue
		}
		if !workspace.MatchWorktreeInclude(patterns, name) {
			continue
		}
		source := a.joinPath(root, name)
		destination := a.joinPath(target, name)
		if _, statErr := backend.Stat(ctx, destination); statErr == nil {
			continue
		}
		data, _, readErr := backend.ReadBytes(ctx, source)
		if readErr != nil {
			continue
		}
		if writeErr := backend.WriteBytes(ctx, destination, data, 0o644); writeErr != nil {
			return copied, writeErr
		}
		copied++
	}
	return copied, nil
}

func removeAgentWorktree(ctx context.Context, backend *core.Client, root, path string) error {
	if backend == nil || root == "" || path == "" {
		return fmt.Errorf("隔离 worktree 信息不完整")
	}
	worktreeBase := filepath.Clean(filepath.Join(filepath.Dir(root), ".vael-worktrees")) + string(filepath.Separator)
	cleanPath := filepath.Clean(path)
	if !filepath.IsAbs(path) || cleanPath == filepath.Clean(root) || !strings.HasPrefix(cleanPath+string(filepath.Separator), worktreeBase) {
		return fmt.Errorf("worktree 路径无效")
	}
	_, err := backend.Git(ctx, root, "worktree", "remove", path)
	return err
}
