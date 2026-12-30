package main

import (
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

var inlineDiffIcon = lineIcon(`<path d="M5 4h14v16H5z"/><path d="M8 8h2m4 0h4M8 12h2m4 0h4M8 16h2m4 0h4"/><path d="M10 7v2m0 2v2m0 2v2"/>`)
var splitDiffIcon = lineIcon(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M12 4v16M6 8h3m-3 4h3m6-4h3m-3 4h3"/>`)
var swapSidesIcon = lineIcon(`<polyline points="7 8 3 12 7 16"/><line x1="3" y1="12" x2="21" y2="12"/><polyline points="17 8 21 12 17 16"/>`)
var expandAllIcon = lineIcon(`<path d="M4 6h16M4 18h16"/><polyline points="8 9 12 12 16 9"/><polyline points="8 15 12 12 16 15"/>`)

// All file and commit diffs share the last chosen layout, including files
// that arrive after a commit's toolbar has been used while loading.
func (a *app) diffLayoutControls(c *ui.Context, p palette) {
	fullTip := "显示完整文件（展开未修改行）"
	if a.diffExpandUnchanged {
		fullTip = "折叠未修改行"
	}
	if iconButton(c, eyeIcon, fullTip, a.diffExpandUnchanged, p) {
		a.diffExpandUnchanged = !a.diffExpandUnchanged
	}
	if iconButton(c, inlineDiffIcon, "行内对比", a.diffLayout == editor.DiffUnified, p) {
		a.diffLayout = editor.DiffUnified
	}
	if iconButton(c, splitDiffIcon, "分栏对比", a.diffLayout == editor.DiffSplit, p) {
		a.diffLayout = editor.DiffSplit
	}
}

func (a *app) stepDiffHunk(delta int) {
	f := a.active()
	if f == nil {
		return
	}
	if f.diff != nil {
		hunks := f.diff.Hunks()
		if len(hunks) == 0 {
			return
		}
		cur, _ := f.diff.CurrentHunk()
		next := (cur + delta) % len(hunks)
		if next < 0 {
			next += len(hunks)
		}
		f.diff.GoToHunk(next)
		return
	}
	if f.state != nil {
		if delta >= 0 {
			f.state.Run(editor.NextHunk)
		} else {
			f.state.Run(editor.PreviousHunk)
		}
	}
}

func (a *app) revertCurrentHunk() {
	f := a.active()
	if f == nil {
		return
	}
	if f.diff != nil && f.diff.Editable {
		cur, inside := f.diff.CurrentHunk()
		if !inside && len(f.diff.Hunks()) > 0 {
			cur = 0
		}
		if cur >= 0 && cur < len(f.diff.Hunks()) {
			f.diff.Revert(cur)
		}
		return
	}
	if f.state != nil {
		f.state.Run(editor.RevertHunk)
	}
}

func (a *app) saveDiffTab(tab *fileTab) {
	if tab == nil || tab.diff == nil || tab.diffSavePath == "" || tab.diffSaving || tab.diff.New == nil {
		return
	}
	// If the same file is open in an editor tab sharing the buffer, save through
	// the regular file save pipeline so LSP / format-on-save / stamps stay unified.
	if openTab := a.tabForPath(tab.diffSavePath); openTab != nil && openTab.state != nil && openTab.state.Buffer == tab.diff.New {
		a.saveTab(openTab)
		return
	}
	buf := tab.diff.New
	if text := saveText(buf.String(), a.trimOnSave, a.finalNewline); text != buf.String() {
		buf.Edit(editor.Edit{Start: 0, End: buf.Len(), Text: text})
	}
	tab.diffSaving = true
	path := tab.diffSavePath
	text, original := buf.String(), tab.diffOriginal
	gen, backend, ctx := a.generation, a.backend, a.projectCtx
	go func() {
		stamp, err := backend.Save(ctx, path, original, text)
		a.update(func() {
			if gen != a.generation {
				return
			}
			tab.diffSaving = false
			a.report(err)
			if err == nil {
				tab.diffOriginal = text
				a.stamps[path] = stamp
				delete(a.stale, path)
				if buf.String() == text {
					buf.MarkSaved()
				}
				a.refreshGit()
				a.message, a.messageKind = "已保存 "+filepath.Base(path)+"。", "success"
			}
		})
	}()
}

func (a *app) fileDiffToolbar(c *ui.Context, p palette, tab *fileTab) {
	ui.Row(c).FillWidth().Height(32).Shrink(0).Padding(0, 6).Gap(4).AlignItems(ui.Center).Children(func() {
		title := "文件差异"
		if tab != nil && tab.diff != nil {
			if hunks := tab.diff.Hunks(); len(hunks) > 0 {
				cur, _ := tab.diff.CurrentHunk()
				if cur < 0 {
					cur = 0
				}
				title = fmt.Sprintf("变更块 %d / %d", cur+1, len(hunks))
			}
		}
		ui.Text(c, title).FontSize(11).TextColor(p.muted).FontFeatures("tnum")
		if tab != nil && tab.diff != nil && len(tab.diff.Hunks()) > 0 {
			if smallIconButton(c, arrowUpIcon, "上一个变更块", p) {
				a.stepDiffHunk(-1)
			}
			if smallIconButton(c, arrowDownIcon, "下一个变更块", p) {
				a.stepDiffHunk(1)
			}
		}
		ui.Spacer(c)
		if tab != nil && tab.diff != nil && tab.diffSavePath != "" {
			editLabel := "编辑"
			if tab.diff.Editable {
				editLabel = "编辑中"
			}
			if quiet(c, editLabel, tab.diff.Editable, p) {
				tab.diff.Editable = !tab.diff.Editable
				tab.diff.HunkActions = tab.diff.Editable
			}
			if tab.diff.New != nil && tab.diff.New.Modified() {
				if ui.PrimaryButton(c, "保存").Height(24).Disabled(tab.diffSaving).Clicked() {
					a.saveDiffTab(tab)
				}
			}
		}
		a.diffReviewToolbarControls(c, p)
		if iconButton(c, swapSidesIcon, "交换对比两侧", false, p) {
			a.swapDiffSides(tab)
		}
		a.diffLayoutControls(c, p)
	})
	ui.Divider(c)
}
