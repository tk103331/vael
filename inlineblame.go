package main

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui/editor"
	"vael/internal/workspace"
)

func revealInSystemLabel() string {
	switch runtime.GOOS {
	case "darwin":
		return "在访达中显示"
	case "windows":
		return "在资源管理器中显示"
	default:
		return "在文件管理器中显示"
	}
}

func trashItemLabel() string {
	if runtime.GOOS == "windows" {
		return "移到回收站"
	}
	return "移到废纸篓"
}

func formatInlineBlame(commit workspace.LineCommit, now time.Time) string {
	if commit.Hash == "" {
		return "尚未提交"
	}
	var parts []string
	if commit.Author != "" {
		parts = append(parts, commit.Author)
	}
	if commit.Time > 0 {
		t := time.Unix(commit.Time, 0)
		d := now.Sub(t)
		switch {
		case d < time.Minute:
			parts = append(parts, "刚刚")
		case d < time.Hour:
			parts = append(parts, fmt.Sprintf("%d 分钟前", int(d.Minutes())))
		case d < 24*time.Hour:
			parts = append(parts, fmt.Sprintf("%d 小时前", int(d.Hours())))
		case d < 30*24*time.Hour:
			parts = append(parts, fmt.Sprintf("%d 天前", int(d.Hours()/24)))
		case d < 365*24*time.Hour:
			parts = append(parts, fmt.Sprintf("%d 个月前", max(1, int(d.Hours()/(24*30)))))
		default:
			parts = append(parts, t.Format("2006-01-02"))
		}
	}
	if len(parts) == 0 {
		parts = append(parts, shortCommit(commit.Hash))
	}
	if s := strings.TrimSpace(commit.Subject); s != "" {
		parts = append(parts, s)
	}
	return strings.Join(parts, " · ")
}

func lineEndOffset(buf *editor.Buffer, line int) int {
	if buf == nil || line < 0 || line >= buf.LineCount() {
		return 0
	}
	snap := buf.Snapshot()
	start := snap.LineStart(line)
	text := snap.Line(line)
	return start + len(strings.TrimRight(text, "\r\n"))
}

func (a *app) debugOwnsInlays() bool {
	return a.debug != nil && a.debug.stopped && a.debugInlineValues
}

func (a *app) resetInlineBlame() {
	if a.blameTimer != nil {
		a.blameTimer.Stop()
		a.blameTimer = nil
	}
	if a.blameCancel != nil {
		a.blameCancel()
		a.blameCancel = nil
	}
	a.blameReqID++
	a.blamePath = ""
	a.blameLine = -1
	a.blameVersion = 0
}

func (a *app) clearInlineBlameInlays() {
	if a.debugOwnsInlays() {
		return
	}
	for _, tab := range a.tabs {
		if tab.state != nil {
			tab.state.SetInlays(nil)
		}
	}
}

func (a *app) toggleInlineBlame() {
	a.inlineBlame = !a.inlineBlame
	a.resetInlineBlame()
	if !a.inlineBlame {
		a.clearInlineBlameInlays()
		a.message, a.messageKind = "已关闭行内 Git Blame。", "info"
	} else {
		a.message, a.messageKind = "已开启行内 Git Blame。", "success"
	}
}

// updateInlineBlame tracks the active tab's cursor line and schedules a
// debounced blame query to display trailing commit info via editor.Inlay.
func (a *app) updateInlineBlame(tab *fileTab) {
	if tab == nil || tab.state == nil || tab != a.active() {
		return
	}
	if a.debugOwnsInlays() {
		return
	}
	if !a.inlineBlame || a.repo == nil || a.disconnected || tab.diff != nil || tab.commitDiff != nil {
		if a.blamePath != "" {
			a.resetInlineBlame()
			tab.state.SetInlays(nil)
		}
		return
	}
	line := tab.state.CursorPos().Line
	version := tab.state.Buffer.Version()
	if tab.path == a.blamePath && line == a.blameLine && version == a.blameVersion {
		return
	}
	if a.blameTimer != nil {
		a.blameTimer.Stop()
	}
	if a.blameCancel != nil {
		a.blameCancel()
		a.blameCancel = nil
	}
	tab.state.SetInlays(nil)
	a.blamePath = tab.path
	a.blameLine = line
	a.blameVersion = version
	a.blameReqID++
	reqID := a.blameReqID
	gen := a.generation
	path := tab.path
	root := a.repo.Root
	a.blameTimer = time.AfterFunc(350*time.Millisecond, func() {
		a.update(func() {
			if gen != a.generation || reqID != a.blameReqID || !a.inlineBlame || a.repo == nil || a.disconnected || a.debugOwnsInlays() {
				return
			}
			cur := a.active()
			if cur == nil || cur.state == nil || cur.path != path || cur.state.CursorPos().Line != line || cur.state.Buffer.Version() != version {
				return
			}
			rel, err := a.gitRel(root, path)
			if err != nil || rel == "" || strings.HasPrefix(rel, "..") {
				return
			}
			rel = filepath.ToSlash(rel)
			text := cur.state.Buffer.String()
			ctx, cancel := context.WithTimeout(a.projectCtx, 4*time.Second)
			a.blameCancel = cancel
			backend := a.backend
			go func() {
				commit, err := backend.BlameLine(ctx, root, rel, []byte(text), line+1)
				a.update(func() {
					cancel()
					if gen != a.generation || reqID != a.blameReqID || !a.inlineBlame || a.debugOwnsInlays() {
						return
					}
					if err != nil {
						return
					}
					cur := a.active()
					if cur == nil || cur.state == nil || cur.path != path || cur.state.CursorPos().Line != line || cur.state.Buffer.Version() != version {
						return
					}
					eol := lineEndOffset(cur.state.Buffer, line)
					cur.state.SetInlays([]editor.Inlay{{
						Offset:   eol,
						Text:     "   " + formatInlineBlame(commit, time.Now()),
						Trailing: true,
						Ellipsis: "…",
					}})
				})
			}()
		})
	})
}
