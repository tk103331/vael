package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"vael/internal/workspace"
)

// --- Commit Panel Tree View & Batch Stage/Unstage/Discard ---

type changeTreeNode struct {
	name     string
	dirPath  string
	children []*changeTreeNode
	files    []workspace.Change
}

func buildChangeTree(changes []workspace.Change) *changeTreeNode {
	root := &changeTreeNode{}
	for _, ch := range changes {
		parts := strings.Split(filepath.ToSlash(ch.Path), "/")
		cur := root
		for i := 0; i < len(parts)-1; i++ {
			seg := parts[i]
			var next *changeTreeNode
			for _, child := range cur.children {
				if child.name == seg {
					next = child
					break
				}
			}
			if next == nil {
				dirPath := seg
				if cur.dirPath != "" {
					dirPath = cur.dirPath + "/" + seg
				}
				next = &changeTreeNode{name: seg, dirPath: dirPath}
				cur.children = append(cur.children, next)
			}
			cur = next
		}
		cur.files = append(cur.files, ch)
	}
	compactChangeTree(root)
	return root
}

// compactChangeTree collapses chains of single-child folders (e.g. internal/core).
func compactChangeTree(node *changeTreeNode) {
	sort.Slice(node.children, func(i, j int) bool { return node.children[i].name < node.children[j].name })
	sort.Slice(node.files, func(i, j int) bool { return node.files[i].Path < node.files[j].Path })
	for _, child := range node.children {
		for len(child.children) == 1 && len(child.files) == 0 {
			only := child.children[0]
			child.name = child.name + "/" + only.name
			child.dirPath = only.dirPath
			child.children = only.children
			child.files = only.files
		}
		compactChangeTree(child)
	}
}

func (a *app) stageAllChanges() {
	if a.repo == nil || a.gitBusy {
		return
	}
	backend, ctx, root := a.backend, a.projectCtx, a.repo.Root
	a.runGitAction(func() error {
		_, err := backend.Git(ctx, root, "add", "-A")
		return err
	}, nil)
}

func (a *app) unstageAllChanges() {
	if a.repo == nil || a.gitBusy {
		return
	}
	backend, ctx, root := a.backend, a.projectCtx, a.repo.Root
	a.runGitAction(func() error {
		_, err := backend.Git(ctx, root, "reset", "HEAD", "--")
		return err
	}, nil)
}

func (a *app) discardAllUnstagedChanges() {
	if a.repo == nil || a.gitBusy {
		return
	}
	backend, ctx, root := a.backend, a.projectCtx, a.repo.Root
	a.runGitAction(func() error {
		if _, err := backend.Git(ctx, root, "checkout", "--", "."); err != nil {
			return err
		}
		_, err := backend.Git(ctx, root, "clean", "-fd")
		return err
	}, func() {
		a.message, a.messageKind = "已放弃全部工作区更改。", "info"
	})
}

func (a *app) stageFolderChanges(dirPath string, staged bool) {
	if a.repo == nil || a.gitBusy || dirPath == "" {
		return
	}
	backend, ctx, root := a.backend, a.projectCtx, a.repo.Root
	a.runGitAction(func() error {
		if staged {
			_, err := backend.Git(ctx, root, "reset", "HEAD", "--", dirPath)
			return err
		}
		_, err := backend.Git(ctx, root, "add", "-A", "--", dirPath)
		return err
	}, nil)
}

func (a *app) renderChangeTree(c *ui.Context, p palette, node *changeTreeNode, staged bool, depth int) {
	for _, dir := range node.children {
		dir := dir
		ui.Row(c.Key(fmt.Sprintf("%v-dir-%s", staged, dir.dirPath))).FillWidth().Height(22).
			Padding(0, 2, 0, float32(depth*10)).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, folderIcon).Size(11, 11).TextColor(p.accent).Shrink(0)
			ui.Text(c, dir.name).FontSize(11).FontWeight(600).TextColor(p.muted).
				Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(dir.dirPath)
			if !a.gitBusy {
				icon, tip := plusIcon, "暂存目录 "+dir.dirPath
				if staged {
					icon, tip = minusIcon, "取消暂存目录 "+dir.dirPath
				}
				if smallIconButton(c, icon, tip, p) {
					a.stageFolderChanges(dir.dirPath, staged)
				}
			}
		})
		a.renderChangeTree(c, p, dir, staged, depth+1)
	}
	for _, ch := range node.files {
		a.gitChangeRowIndented(c, p, ch, staged, float32(depth*10), path.Base(filepath.ToSlash(ch.Path)))
	}
}

// --- Commit Patch Copy & Export ---

func (a *app) readCommitPatch(ctx context.Context, hash string) (string, error) {
	if a.repo == nil || hash == "" {
		return "", fmt.Errorf("未指定提交")
	}
	out, err := a.backend.Git(ctx, a.repo.Root, "format-patch", "-1", "--stdout", hash)
	if err == nil && strings.TrimSpace(out) != "" {
		return out, nil
	}
	return a.backend.Git(ctx, a.repo.Root, "show", "--binary", hash)
}

func (a *app) copyCommitPatch(hash string) {
	if !a.requireProject() || a.repo == nil || hash == "" {
		return
	}
	ctx, cancel := context.WithTimeout(a.projectCtx, 15*time.Second)
	gen := a.generation
	go func() {
		defer cancel()
		patch, err := a.readCommitPatch(ctx, hash)
		a.update(func() {
			if gen != a.generation {
				return
			}
			if err != nil {
				a.report(err)
				return
			}
			mygo.Clipboard.WriteText(patch)
			a.message, a.messageKind = "已复制提交 "+shortCommit(hash)+" 的 Patch 到剪贴板。", "success"
		})
	}()
}

func (a *app) exportCommitPatch(hash string) {
	if !a.requireProject() || a.repo == nil || hash == "" {
		return
	}
	if a.connection != nil {
		a.copyCommitPatch(hash)
		return
	}
	defaultPath := filepath.Join(a.repo.Root, shortCommit(hash)+".patch")
	parent := a.win
	gen := a.generation
	go func() {
		dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      parent,
			Title:       "导出提交 Patch",
			DefaultPath: defaultPath,
		})
		if err != nil || dest == "" {
			return
		}
		ctx, cancel := context.WithTimeout(a.projectCtx, 15*time.Second)
		defer cancel()
		patch, err := a.readCommitPatch(ctx, hash)
		if err == nil {
			err = os.WriteFile(dest, []byte(patch), 0o644)
		}
		a.update(func() {
			if gen != a.generation {
				return
			}
			if err != nil {
				a.report(err)
				return
			}
			a.message, a.messageKind = "已导出 Patch 到 "+filepath.Base(dest)+"。", "success"
		})
	}()
}

// --- AI Commit Message Generation (via configured ACP Agent) ---

func isSecretDiffFile(relPath string) bool {
	base := strings.ToLower(path.Base(filepath.ToSlash(relPath)))
	if base == ".env" || strings.HasPrefix(base, ".env.") || strings.HasSuffix(base, ".env") {
		return true
	}
	for _, ext := range []string{".pem", ".key", ".p12", ".pfx", ".jks", ".keystore"} {
		if strings.HasSuffix(base, ext) {
			return true
		}
	}
	for _, kw := range []string{"secret", "credential", "id_rsa", "id_ed25519", ".htpasswd"} {
		if strings.Contains(base, kw) {
			return true
		}
	}
	return false
}

func sanitizeDiffForAI(rawDiff string, maxChars int) string {
	if rawDiff == "" {
		return ""
	}
	sections := strings.Split("\n"+rawDiff, "\ndiff --git ")
	var kept []string
	for i, sec := range sections {
		if i == 0 || strings.TrimSpace(sec) == "" {
			continue
		}
		firstLine, _, _ := strings.Cut(sec, "\n")
		parts := strings.Fields(firstLine)
		filePath := ""
		if len(parts) >= 2 {
			filePath = strings.TrimPrefix(parts[1], "b/")
		}
		if filePath != "" && isSecretDiffFile(filePath) {
			kept = append(kept, fmt.Sprintf("diff --git %s\n(敏感文件内容已省略)", firstLine))
			continue
		}
		kept = append(kept, "diff --git "+sec)
	}
	joined := strings.Join(kept, "\n")
	if maxChars > 0 && len(joined) > maxChars {
		joined = joined[:maxChars] + "\n...(diff 已截断)"
	}
	return joined
}

func cleanAICommitOutput(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		if nl := strings.IndexByte(s, '\n'); nl >= 0 {
			s = s[nl+1:]
		}
		if idx := strings.LastIndex(s, "```"); idx >= 0 {
			s = s[:idx]
		}
	}
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "`\"'")
	return strings.TrimSpace(s)
}

func (a *app) generateAICommitMessage() {
	if a.aiCommitBusy {
		if a.aiCommitCancel != nil {
			a.aiCommitCancel()
		}
		a.aiCommitBusy = false
		return
	}
	if !a.requireProject() || a.repo == nil {
		a.message, a.messageKind = "请先打开一个 Git 仓库。", "info"
		return
	}
	agent := a.agents.Chosen(a.agentChosen)
	if agent == nil && len(a.agents.Items) > 0 {
		agent = &a.agents.Items[0]
	}
	if agent == nil || strings.TrimSpace(agent.Command) == "" {
		a.message, a.messageKind = "请先在「设置 → ACP Agent」中添加一个 Agent 以使用 AI 生成提交信息。", "info"
		a.settingsOpen = true
		a.settingsSection = settingsAgent
		return
	}
	ctx, cancel := context.WithTimeout(a.projectCtx, 45*time.Second)
	a.aiCommitCancel = cancel
	a.aiCommitBusy = true
	gen := a.generation
	root := a.repo.Root
	backend := a.backend
	connSpec := a.connection
	agentCmd, agentEnv := agent.Command, agent.Env
	userHint := strings.TrimSpace(a.commit)

	go func() {
		defer cancel()
		diff, _ := backend.Git(ctx, root, "diff", "--cached", "--no-color")
		scope := "已暂存更改"
		if strings.TrimSpace(diff) == "" {
			diff, _ = backend.Git(ctx, root, "diff", "--no-color")
			scope = "工作区更改"
		}
		diff = sanitizeDiffForAI(diff, 14000)
		recentLog, _ := backend.Git(ctx, root, "log", "-n", "5", "--pretty=%s")
		var untracked []string
		for _, ch := range a.repo.Changes {
			if ch.Code == "??" {
				untracked = append(untracked, ch.Path)
			}
		}
		if strings.TrimSpace(diff) == "" && len(untracked) == 0 {
			a.update(func() {
				if gen == a.generation {
					a.aiCommitBusy = false
					a.message, a.messageKind = "当前没有可用于生成提交信息的更改。", "info"
				}
			})
			return
		}
		var prompt strings.Builder
		prompt.WriteString("请根据以下 Git 更改生成一条简洁准确的 Git commit message。只输出提交信息本身，不要加引号、代码块或多余解释。首行尽量控制在 72 字符以内，风格与近期提交保持一致。\n")
		if userHint != "" {
			prompt.WriteString("\n用户补充提示：\n" + userHint + "\n")
		}
		if strings.TrimSpace(recentLog) != "" {
			prompt.WriteString("\n近期提交风格参考：\n" + strings.TrimSpace(recentLog) + "\n")
		}
		if len(untracked) > 0 && scope == "工作区更改" {
			prompt.WriteString("\n未跟踪的新文件：\n" + strings.Join(untracked, "\n") + "\n")
		}
		if diff != "" {
			prompt.WriteString("\n" + scope + " Diff：\n" + diff + "\n")
		}

		var collected strings.Builder
		conn, err := startACP(ctx, connSpec, agentCmd, agentEnv, func(msg acpMessage) {
			if msg.Method != "session/update" {
				return
			}
			var u acpUpdate
			if json.Unmarshal(msg.Params, &u) != nil || u.Update.SessionUpdate != "agent_message_chunk" {
				return
			}
			var block acpContent
			if json.Unmarshal(u.Update.Content, &block) != nil || block.Text == "" {
				return
			}
			collected.WriteString(block.Text)
			preview := cleanAICommitOutput(collected.String())
			a.update(func() {
				if gen == a.generation && a.aiCommitBusy {
					a.commit = preview
				}
			})
		})
		if err != nil {
			a.update(func() {
				if gen == a.generation {
					a.aiCommitBusy = false
					a.report(fmt.Errorf("启动 AI Agent 失败：%w", err))
				}
			})
			return
		}
		defer conn.close()
		var initRes acpInitialize
		if err := conn.call(ctx, "initialize", map[string]any{
			"protocolVersion": acpProtocolVersion,
			"clientInfo":      map[string]any{"name": "Vael", "version": "1.0"},
		}, &initRes); err != nil {
			a.update(func() {
				if gen == a.generation {
					a.aiCommitBusy = false
					a.report(err)
				}
			})
			return
		}
		var sess acpSession
		if err := conn.call(ctx, "session/new", map[string]any{
			"cwd":        root,
			"mcpServers": []any{},
		}, &sess); err != nil {
			a.update(func() {
				if gen == a.generation {
					a.aiCommitBusy = false
					a.report(err)
				}
			})
			return
		}
		var promptRes map[string]any
		err = conn.call(ctx, "session/prompt", map[string]any{
			"sessionId": sess.SessionID,
			"prompt":    []any{map[string]any{"type": "text", "text": prompt.String()}},
		}, &promptRes)
		finalText := cleanAICommitOutput(collected.String())
		a.update(func() {
			if gen != a.generation {
				return
			}
			a.aiCommitBusy = false
			if err != nil && ctx.Err() == nil {
				a.report(err)
				return
			}
			if finalText != "" {
				a.commit = finalText
				a.message, a.messageKind = "已由 Agent 生成提交信息。", "success"
			}
		})
	}()
}
