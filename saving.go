package main

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// Saving: what the settings do to a file as it is saved, and the files
// saved on their own, as Zed and Sublime Text do.

// How a file is saved on its own, from the settings.
const (
	autoSaveOff = iota
	autoSaveOnLeave
	autoSaveAfterDelay
)

// autoSaveChoices are what the settings offer for the automatic save.
var autoSaveChoices = []settingsOption{
	{"关闭", autoSaveOff},
	{"切换文件时", autoSaveOnLeave},
	{"停顿一秒后", autoSaveAfterDelay},
}

// saveText is the text a file is saved with: what the settings take off its
// lines, and add to its end.
func saveText(text string, trim, finalNewline bool) string {
	if trim {
		lines := strings.Split(text, "\n")
		for i, line := range lines {
			lines[i] = strings.TrimRight(line, " \t")
		}
		text = strings.Join(lines, "\n")
	}
	if finalNewline && text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return text
}

// prepareSave puts in the buffer what the settings take off a file as it is
// saved, so that what is saved is what is seen, in one change the editor
// can undo.
func (a *app) prepareSave(tab *fileTab) {
	if tab == nil || tab.state == nil {
		return
	}
	buffer := tab.state.Buffer
	if text := saveText(buffer.String(), a.trimOnSave, a.finalNewline); text != buffer.String() {
		buffer.Edit(editor.Edit{Start: 0, End: buffer.Len(), Text: text})
	}
}

// saveTab saves a file, as the settings ask it to be saved: the text is
// tidied, the language server may organize imports / fix / format it, and then
// it is written.
func (a *app) saveTab(tab *fileTab) {
	a.saveTabManual(tab, true, nil)
}

// Run a follow-up only after the same buffer was saved successfully.
func (a *app) saveTabThen(tab *fileTab, saved func()) {
	a.saveTabManual(tab, true, saved)
}

func (a *app) saveTabManual(tab *fileTab, manual bool, saved func()) {
	if tab == nil || tab.state == nil || tab.saving {
		return
	}
	if tab.untitled {
		if manual {
			a.openSaveAs(tab)
		}
		return
	}
	// Saving is working on the file for good, so the tab stops being a
	// preview.
	tab.preview = false
	a.prepareSave(tab)
	finish := func() {
		if a.formatOnSave && a.formatDocument(tab, func() { a.writeFile(tab, saved) }) {
			return
		}
		a.writeFile(tab, saved)
	}
	if manual {
		var kinds []string
		if a.organizeImportsOnSave {
			kinds = append(kinds, "source.organizeImports")
		}
		if a.fixAllOnSave {
			kinds = append(kinds, "source.fixAll")
		}
		if len(kinds) > 0 && a.runSaveCodeActions(tab, kinds, finish) {
			return
		}
	}
	finish()
}

// writeFile writes what the buffer of a file holds.
func (a *app) writeFile(tab *fileTab, saved func()) {
	if tab == nil || tab.state == nil || tab.saving {
		return
	}
	tab.saving = true
	path := tab.path
	text, original := tab.state.Buffer.String(), tab.original
	generation := a.generation
	backend := a.backend
	ctx := a.projectCtx
	go func() {
		stamp, err := backend.Save(ctx, path, original, text)
		a.update(func() {
			if generation != a.generation {
				return
			}
			tab.saving = false
			a.report(err)
			if err == nil && tab.path == path {
				tab.original = text
				a.stamps[tab.path] = stamp
				delete(a.stale, tab.path)
				a.lspDidSave(tab, text)
				if text == tab.state.Buffer.String() {
					tab.state.Buffer.MarkSaved()
					if saved != nil {
						saved()
					}
				}
				a.refreshGit()
				if strings.HasSuffix(strings.ReplaceAll(tab.path, `\`, "/"), "/"+launchJSON) {
					a.loadDAPConfigs()
				}
			}
		})
	}()
}

// autoSaveOnChange saves a file a moment after its text stopped changing,
// as the settings ask.
func (a *app) autoSaveOnChange(tab *fileTab) {
	if a.autoSave != autoSaveAfterDelay || tab == nil || tab.state == nil {
		return
	}
	// A file in a merge conflict waits for the toolbar's Save and Stage:
	// writing its markers on a delay would save a half-resolved file.
	if len(a.conflictOf(tab)) > 0 || a.conflictChange(tab.path) != nil {
		return
	}
	if tab.saving || tab.untitled || !tab.state.Buffer.Modified() {
		return
	}
	version := tab.state.Buffer.Version()
	if tab.autoSaveAt == version {
		// This version is already on its way to be saved.
		return
	}
	tab.autoSaveAt = version
	time.AfterFunc(time.Second, func() {
		a.update(func() {
			if tab.state == nil || tab.state.Buffer.Version() != version {
				return
			}
			a.saveTabManual(tab, false, nil)
		})
	})
}

// autoSaveOnLeave saves the file that was open when another one takes its
// place, as the settings ask.
func (a *app) autoSaveOnLeave() {
	active := a.active()
	path := ""
	if active != nil {
		path = active.path
	}
	if a.lastActive == path {
		return
	}
	previous := a.lastActiveTab
	a.lastActiveTab, a.lastActive = active, path
	if a.autoSave != autoSaveOnLeave || previous == nil || previous == active {
		return
	}
	if previous.state != nil && !previous.untitled && previous.state.Buffer.Modified() && !previous.saving {
		a.saveTabManual(previous, false, nil)
	}
}

// savingSettings is what the settings say of saving files.
func (a *app) savingSettings(c *ui.Context, p palette) {
	a.settingsChoice(c, p, "自动保存", "文件自己保存的时机", autoSaveChoices, &a.autoSave)
	a.settingsSwitch(c, p, "保存时去掉行尾空格", "去掉每行末尾的空格与制表符", &a.trimOnSave)
	a.settingsSwitch(c, p, "保存时补上末尾换行", "文件末尾没有换行时补上一个", &a.finalNewline)
	a.settingsSwitch(c, p, "保存时格式化", "先让语言服务器格式化，再写盘", &a.formatOnSave)
	a.settingsSwitch(c, p, "保存时整理导入", "手动保存时通过语言服务器整理 import（source.organizeImports）", &a.organizeImportsOnSave)
	a.settingsSwitch(c, p, "保存时自动修复", "手动保存时通过语言服务器应用自动修复（source.fixAll）", &a.fixAllOnSave)
	a.settingsSwitch(c, p, "Diff 默认进入编辑模式", "打开工作区差异时直接允许就地编辑右侧文件", &a.diffEditMode)
	a.settingsSwitch(c, p, "行内 Git Blame", "在当前行行尾淡色显示最后修改者、时间与提交摘要", &a.inlineBlame)
	a.settingsSwitch(c, p, "启动时打开欢迎页", "启动 Vael 且未指定路径时显示欢迎页，而非自动恢复上次项目", &a.startupWelcome)
	a.settingsSwitch(c, p, "退出前确认", "关闭主窗口退出 Vael 前弹出确认提示", &a.confirmBeforeQuit)
}
