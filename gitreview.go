package main

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"vael/internal/workspace"
)

const reviewTitle = "全部未提交更改"

type reviewChange struct {
	change workspace.Change
	staged bool
	token  string
}

func (r *reviewChange) section() string {
	if r.change.Conflicted() {
		return "冲突"
	}
	if r.staged {
		return "已暂存"
	}
	return "工作区"
}

func (f *commitDiffFile) key() string {
	if f.review != nil {
		return f.review.section() + ":" + f.path
	}
	return f.path
}

func (a *app) openReview() {
	if !a.requireProject() {
		return
	}
	if a.repo == nil {
		a.message, a.messageKind = "请先打开一个 Git 仓库。", "info"
		return
	}
	for i, tab := range a.tabs {
		if d := tab.commitDiff; d != nil && d.working {
			a.focusTab(i)
			a.refreshGit()
			return
		}
	}
	d := &commitDiff{working: true, subject: reviewTitle, loading: true}
	a.tabs = append(a.tabs, &fileTab{path: reviewTitle, commitDiff: d})
	a.focusTab(len(a.tabs) - 1)
	a.refreshGit()
}

// The two sides of a partially staged file have different bases and actions.
// Keep them separate, including each section's fold state across refreshes.
func (a *app) refreshReview(d *commitDiff) {
	if d.cancel != nil {
		d.cancel()
		d.cancel = nil
	}
	folds := make(map[string]bool, len(d.files))
	for i := range d.files {
		folds[d.files[i].key()] = d.files[i].folded
	}
	d.files, d.loading, d.err = nil, false, a.gitError
	if a.repo == nil {
		return
	}
	for _, staged := range []bool{false, true} {
		for _, change := range a.repo.Changes {
			if staged && (!change.Staged() || change.Conflicted()) {
				continue
			}
			if !staged && !change.Unstaged() && !change.Conflicted() {
				continue
			}
			code, _ := gitChangeStatus(change, staged)
			f := commitDiffFile{code: code, path: change.Path, original: change.Path,
				review: &reviewChange{change: change, staged: staged}}
			if staged && change.Original != "" {
				f.original = change.Original
			}
			if change.Conflicted() {
				f.note = "合并冲突，请打开文件解决。"
			}
			var known bool
			f.folded, known = folds[f.key()]
			if !known {
				// Bound automatic reads for a large status, especially over SSH.
				f.folded = len(d.files) >= 12
			}
			d.files = append(d.files, f)
		}
	}
	a.loadReviewFiles(d)
}

// One sequential reader per tab. Expanding another file during a load queues
// it for the next pass. Closing the tab or refreshing cancels outstanding I/O.
func (a *app) loadReviewFiles(d *commitDiff) {
	if d.loading || a.repo == nil || a.disconnected {
		return
	}
	var pending []*commitDiffFile
	for i := range d.files {
		f := &d.files[i]
		if !f.folded && f.diff == nil && f.note == "" {
			pending = append(pending, f)
		}
	}
	if len(pending) == 0 {
		return
	}
	ctx, cancel := context.WithCancel(a.projectCtx)
	d.cancel, d.loading = cancel, true
	backend, root := a.backend, a.repo.Root
	go func() {
		for _, f := range pending {
			if ctx.Err() != nil {
				return
			}
			r := f.review
			patch, err := backend.GitPatch(ctx, root, r.change, r.staged)
			diff, note := reviewPatchView(patch, err)
			a.update(func() {
				if ctx.Err() != nil {
					return
				}
				f.diff, f.note, r.token = diff, note, patch.Token
				if diff != nil {
					lang := a.languageForFile(f.path)
					diff.Old.SetLanguage(lang)
					diff.New.SetLanguage(lang)
					if r.token != "" {
						diff.RenderSeparator = func(c *ui.Context, sep ui.Element, s *editor.DiffSeparator) {
							a.reviewHunk(c, sep, s, r)
						}
					}
				}
			})
		}
		a.update(func() {
			if ctx.Err() != nil {
				return
			}
			cancel()
			d.cancel, d.loading = nil, false
			a.loadReviewFiles(d)
		})
	}()
}

func reviewPatchView(patch workspace.GitPatch, err error) (*editor.DiffState, string) {
	if err != nil {
		return nil, "读取差异失败：" + err.Error()
	}
	if !utf8.Valid(patch.Data) || bytes.IndexByte(patch.Data, 0) >= 0 {
		return nil, "二进制或非 UTF-8 文件"
	}
	files, err := editor.ParsePatch(string(patch.Data))
	if err != nil {
		return nil, "解析差异失败：" + err.Error()
	}
	if len(files) != 1 {
		return nil, "无法单独显示差异，请刷新或打开文件查看。"
	}
	file := files[0]
	if file.Binary {
		return nil, "二进制文件"
	}
	if len(file.Hunks) == 0 {
		if file.OldMode != "" && file.NewMode != "" {
			return nil, file.OldMode + " → " + file.NewMode
		}
		return nil, "没有文本差异"
	}
	diff := &editor.DiffState{FitContent: true}
	diff.SetPatch(file)
	return diff, ""
}

func (a *app) reviewHunk(c *ui.Context, sep ui.Element, s *editor.DiffSeparator, r *reviewChange) {
	// SetPatch labels each separator with the original Git range.
	first, _, _ := strings.Cut(strings.TrimPrefix(s.Header, "@@ -"), ",")
	line, err := strconv.Atoi(first)
	if err != nil {
		editor.DefaultSeparator(c, sep, s)
		return
	}
	p := a.colors()
	label := "暂存此块"
	if r.staged {
		label = "取消暂存此块"
	}
	sep.Row().Padding(0, 8).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, s.Header).Font("monospace").FontSize(10.5).TextColor(p.muted).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(s.Header)
		if quietRow(c, label, true, p).Height(23).Shrink(0).Label(fmt.Sprintf("%s %s:%d", label, r.change.Path, line)).
			Disabled(a.gitBusy || a.refreshing || a.repo == nil).Clicked() {
			backend, ctx, root := a.backend, a.projectCtx, a.repo.Root
			a.runGitAction(func() error {
				return backend.ApplyGitHunk(ctx, root, r.change, r.staged, r.token, line)
			}, nil)
		}
	})
}

func (a *app) reviewActions(c *ui.Context, p palette, r *reviewChange, pane int) {
	if a.repo == nil {
		return
	}
	ui.Text(c, r.section()).FontSize(10.5).TextColor(p.muted).Shrink(0)
	if !r.change.Conflicted() {
		label := "暂存文件"
		if r.staged {
			label = "取消暂存文件"
		}
		if quietRow(c, label, false, p).Height(24).Shrink(0).Label(label + " " + r.change.Path).
			Disabled(a.gitBusy || a.refreshing).Clicked() {
			a.changeStage(r.change, r.staged)
		}
	}
	if (r.change.Conflicted() || !strings.Contains(r.change.Code, "D")) && smallIconButton(c, openFileIcon, "打开文件 "+r.change.Path, p) {
		a.focusPaneOn(pane)
		a.openFile(a.joinPath(a.repo.Root, r.change.Path))
	}
}

func (a *app) changeStage(change workspace.Change, staged bool) {
	backend, ctx, root := a.backend, a.projectCtx, a.repo.Root
	a.runGitAction(func() error {
		if staged {
			return backend.Unstage(ctx, root, change)
		}
		return backend.Stage(ctx, root, change)
	}, nil)
}

func (a *app) openLineCommit() { a.lineCommit(a.active()) }

func (a *app) lineCommit(tab *fileTab) {
	if !a.requireProject() {
		return
	}
	if tab == nil || tab.state == nil || a.repo == nil {
		a.message, a.messageKind = "请先打开 Git 仓库中的文本文件。", "info"
		return
	}
	root, path := a.repo.Root, tab.path
	rel, err := a.gitRel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		a.message, a.messageKind = "文件不在当前仓库中。", "info"
		return
	}
	if a.connection == nil {
		rel = filepath.ToSlash(rel)
	}
	buf := tab.state.Buffer
	line, snapshot := tab.state.CursorPos().Line+1, buf.Snapshot()
	if snapshot.LineStart(line-1) == snapshot.Len() {
		a.message, a.messageKind = "当前行尚未提交。", "info"
		return
	}
	for _, change := range a.repo.Changes {
		if change.Path == rel {
			switch change.Code[0] {
			case '?', 'A':
				a.message, a.messageKind = "当前文件尚未提交。", "info"
				return
			case 'R':
				rel = change.Original
			}
			break
		}
	}
	backend, ctx, active := a.backend, a.projectCtx, a.active()
	go func() {
		var data bytes.Buffer
		_, _ = snapshot.WriteTo(&data)
		commit, err := backend.BlameLine(ctx, root, rel, data.Bytes(), line)
		a.update(func() {
			if ctx.Err() != nil || a.active() != active || a.tabForPath(path) != tab || tab.state.Buffer != buf ||
				buf.Version() != snapshot.Version() || tab.state.CursorPos().Line+1 != line {
				return
			}
			if err != nil {
				a.report(err)
				return
			}
			if commit.Hash == "" {
				a.message, a.messageKind = "当前行尚未提交。", "info"
				return
			}
			a.openCommitDiff(commit.Hash, commit.Subject)
		})
	}()
}
