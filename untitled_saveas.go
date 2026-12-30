package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type saveAsPrompt struct {
	tab   *fileTab
	value string
}

// newUntitledTab opens an in-memory scratch tab without requiring a file name
// upfront. Pasting structured text auto-detects syntax highlighting, and saving
// triggers Save As.
func (a *app) newUntitledTab() {
	a.untitledSeq++
	name := fmt.Sprintf("Untitled-%d", a.untitledSeq)
	buf := editor.NewBuffer("")
	tab := &fileTab{
		path:     name,
		untitled: true,
		state:    &editor.State{Buffer: buf, KeepScrollbars: true, Font: a.editorFont()},
	}
	a.bindSourceActions(tab)
	a.tabs = append(a.tabs, tab)
	a.focusTab(len(a.tabs) - 1)
	a.panelFocus = "editor"
}

// detectLanguageFromContent inspects pasted or newly entered text in an
// untitled/plain buffer and returns a matching editor language name if clear.
func detectLanguageFromContent(text string) string {
	trimmed := strings.TrimSpace(text)
	if len(trimmed) < 4 {
		return ""
	}
	// JSON object or array
	if (strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}")) ||
		(strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]")) {
		var js any
		if json.Unmarshal([]byte(trimmed), &js) == nil {
			return "JSON"
		}
	}
	lower := strings.ToLower(trimmed)
	// Shebang detection
	if strings.HasPrefix(trimmed, "#!") {
		firstLine, _, _ := strings.Cut(lower, "\n")
		switch {
		case strings.Contains(firstLine, "python"):
			return "Python"
		case strings.Contains(firstLine, "node"), strings.Contains(firstLine, "deno"), strings.Contains(firstLine, "bun"):
			return "JavaScript"
		case strings.Contains(firstLine, "sh"), strings.Contains(firstLine, "bash"), strings.Contains(firstLine, "zsh"):
			return "Shell"
		}
	}
	// HTML / XML / SVG
	if strings.HasPrefix(lower, "<!doctype html") || strings.HasPrefix(lower, "<html") {
		return "HTML"
	}
	if strings.HasPrefix(lower, "<?xml") || strings.HasPrefix(lower, "<svg") {
		return "XML"
	}
	// Go
	if strings.HasPrefix(trimmed, "package ") && (strings.Contains(trimmed, "\nfunc ") || strings.Contains(trimmed, "\nimport ") || strings.Contains(trimmed, "\ntype ")) {
		return "Go"
	}
	// SQL
	for _, kw := range []string{"select ", "create table ", "insert into ", "alter table ", "with "} {
		if strings.HasPrefix(lower, kw) && (strings.Contains(lower, " from ") || strings.Contains(lower, " values") || strings.Contains(lower, "table ")) {
			return "SQL"
		}
	}
	// Rust
	if strings.Contains(trimmed, "fn main(") || (strings.Contains(trimmed, "pub fn ") && strings.Contains(trimmed, "let ")) {
		return "Rust"
	}
	// TypeScript
	if (strings.Contains(trimmed, "interface ") || strings.Contains(trimmed, "export type ")) && strings.Contains(trimmed, "{") {
		return "TypeScript"
	}
	// Python
	if (strings.HasPrefix(trimmed, "def ") || strings.HasPrefix(trimmed, "class ") || strings.HasPrefix(trimmed, "from ")) && strings.Contains(trimmed, ":\n") {
		return "Python"
	}
	return ""
}

// maybeAutoDetectLanguage detects the syntax language of an untitled or
// extensionless plain-text tab when content is pasted or typed into it, and
// keeps an emptied untitled tab unmodified.
func (a *app) maybeAutoDetectLanguage(tab *fileTab) {
	if tab == nil || tab.state == nil || tab.diff != nil {
		return
	}
	buf := tab.state.Buffer
	if tab.untitled && buf.Len() == 0 && buf.Modified() {
		buf.MarkSaved()
		return
	}
	if tab.languageOverride != "" || buf.Language() != nil {
		return
	}
	if !tab.untitled && filepath.Ext(tab.path) != "" {
		return
	}
	ver := buf.Version()
	if ver == tab.autoLangCheckedVer || buf.Len() == 0 {
		return
	}
	tab.autoLangCheckedVer = ver
	if name := detectLanguageFromContent(buf.String()); name != "" {
		if lang := a.languageByName(name); lang != nil {
			buf.SetLanguage(lang)
		}
	}
}

func (a *app) openSaveAs(tab *fileTab) {
	if tab == nil || tab.state == nil || tab.diff != nil {
		a.message, a.messageKind = "请先打开一个文本文件。", "info"
		return
	}
	initial := tab.path
	if !tab.untitled && a.root != "" {
		if rel, err := a.relativePath(a.root, tab.path); err == nil {
			initial = rel
		}
	} else if tab.untitled {
		ext := ".txt"
		if lang := tab.state.Buffer.Language(); lang != nil && len(lang.Extensions) > 0 {
			ext = lang.Extensions[0]
		}
		initial = strings.ToLower(tab.path) + ext
	}
	a.saveAsPrompt = &saveAsPrompt{tab: tab, value: initial}
}

func (a *app) saveTabAs(tab *fileTab, target string) {
	target = strings.TrimSpace(target)
	if tab == nil || tab.state == nil || target == "" {
		return
	}
	full := target
	if a.connection == nil {
		if !filepath.IsAbs(full) && a.root != "" {
			full = filepath.Join(a.root, full)
		}
		if abs, err := filepath.Abs(full); err == nil {
			full = abs
		}
	} else if !strings.HasPrefix(full, "/") && a.root != "" {
		full = a.joinPath(a.root, full)
	}

	a.prepareSave(tab)
	tab.saving = true
	tab.preview = false
	text := tab.state.Buffer.String()
	oldPath := tab.path
	wasUntitled := tab.untitled
	gen, backend, ctx := a.generation, a.backend, a.projectCtx
	go func() {
		err := backend.WriteFile(ctx, full, text)
		var stampFile string
		if err == nil {
			stampFile = full
		}
		_, stamp, _ := backend.ReadFile(ctx, stampFile)
		a.update(func() {
			if gen != a.generation {
				return
			}
			tab.saving = false
			if err != nil {
				a.report(err)
				return
			}
			if !wasUntitled {
				a.lspDidClose(tab)
			}
			tab.path = full
			tab.untitled = false
			tab.original = text
			tab.languageOverride = ""
			tab.state.Buffer.SetLanguage(a.languageForFile(full))
			if a.split && a.splitPath == oldPath {
				a.splitPath = full
			}
			a.stamps[full] = stamp
			delete(a.stale, oldPath)
			delete(a.stale, full)
			if tab.state.Buffer.String() == text {
				tab.state.Buffer.MarkSaved()
			}
			a.lspDidOpen(tab)
			a.watchVersion++
			a.updateWatchTargets()
			if a.root != "" {
				a.loadDir(filepath.Dir(full))
				a.refreshIndex()
				a.refreshGit()
			}
			a.message, a.messageKind = "已保存到 "+filepath.Base(full)+"。", "success"
		})
	}()
}

func (a *app) saveAsPromptView(c *ui.Context, p palette) {
	if a.saveAsPrompt == nil {
		return
	}
	open := true
	prompt := a.saveAsPrompt
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(460).Padding(20).Gap(12).Children(func() {
			ui.Text(c, "另存为").FontSize(16).FontWeight(650)
			hint := "输入相对于项目目录的路径或绝对路径"
			if a.root == "" {
				hint = "输入目标文件的完整路径"
			}
			ui.Text(c, hint).FontSize(11.5).TextColor(p.muted)
			input := ui.TextInput(c, &prompt.value).FillWidth().Placeholder("例如 src/notes.go").AutoFocus()
			submitted := input.Submitted()
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				if a.connection == nil && ui.Button(c, "浏览位置…").Clicked() {
					defaultPath := prompt.value
					if !filepath.IsAbs(defaultPath) && a.root != "" {
						defaultPath = filepath.Join(a.root, defaultPath)
					}
					parent := a.win
					go func() {
						chosen, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
							Parent:      parent,
							Title:       "另存为",
							DefaultPath: defaultPath,
						})
						if err == nil && chosen != "" {
							a.update(func() {
								if a.saveAsPrompt == prompt {
									prompt.value = chosen
								}
							})
						}
					}()
				}
				ui.Spacer(c)
				if ui.Button(c, "取消").Clicked() {
					open = false
				}
				if ui.PrimaryButton(c, "保存").Clicked() || submitted {
					target, tab := prompt.value, prompt.tab
					open = false
					a.saveTabAs(tab, target)
				}
			})
		})
	})
	if !open {
		a.saveAsPrompt = nil
	}
}

// compareWithDisk opens a side-by-side editable diff comparing the current
// on-disk file against the tab's unsaved in-memory buffer.
func (a *app) compareWithDisk(tab *fileTab) {
	if tab == nil || tab.state == nil || tab.untitled || !a.requireProject() {
		return
	}
	path := tab.path
	gen, backend, ctx := a.generation, a.backend, a.projectCtx
	go func() {
		diskText, err := backend.Read(ctx, path)
		a.update(func() {
			if gen != a.generation {
				return
			}
			if err != nil {
				a.report(err)
				return
			}
			before := editor.NewBuffer(diskText)
			before.SetLanguage(tab.state.Buffer.Language())
			diff := &editor.DiffState{
				Old: before, New: tab.state.Buffer, Layout: a.diffLayout,
				ExpandUnchanged: a.diffExpandUnchanged,
				Editable:        true,
				HunkActions:     true,
				KeepScrollbars:  true, Font: a.editorFont(), LineHeight: a.editorLineHeight(),
			}
			diffTab := &fileTab{
				path:         filepath.Base(path) + " (磁盘 ↔ 当前编辑)",
				diff:         diff,
				diffFile:     path,
				diffSavePath: path,
				diffOriginal: diskText,
			}
			a.attachDiffReviewHooks(diffTab, path, diff)
			a.tabs = append(a.tabs, diffTab)
			a.focusTab(len(a.tabs) - 1)
		})
	}()
}
