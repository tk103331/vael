package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"vael/internal/core"
)

const (
	terminalFollow = iota
	terminalLight
	terminalDark
)

func terminalColors(mode int) *terminal.Theme {
	switch mode {
	case terminalLight:
		return terminal.LightTheme()
	case terminalDark:
		return terminal.DarkTheme()
	default:
		return nil // MyGo follows the current window theme.
	}
}

func (a *app) setTerminalTheme(mode int) {
	if mode < terminalFollow || mode > terminalDark {
		mode = terminalFollow
	}
	a.terminalTheme = mode
	theme := terminalColors(mode)
	for _, tab := range a.terms {
		tab.term.SetTheme(theme, nil)
	}
}

type shellTab struct {
	term         *terminal.Terminal
	name         string
	dir          string
	script       bool
	split        *terminalPair
	searchOpen   bool
	searchQuery  string
	searchLast   string
	searchStatus terminal.SearchStatus
	searchFocus  bool
}

// Both sessions stay in the tab strip. Selecting either brings its pair back
// with the same widths, and breaking the pair never ends a process.
type terminalPair struct {
	left, right *shellTab
	share       float32
}

func (a *app) currentTerminal() *shellTab {
	if a.termSelected < 0 || a.termSelected >= len(a.terms) {
		return nil
	}
	return a.terms[a.termSelected]
}

func (a *app) selectTerminal(i int) {
	a.termSelected, a.panelFocus = i, "terminal"
}

func (a *app) toggleTerminalSearch() {
	t := a.currentTerminal()
	if t == nil {
		return
	}
	if t.searchOpen {
		a.closeTerminalSearch(t)
		return
	}
	t.searchOpen = true
	t.searchFocus = true
	if t.searchQuery != "" {
		t.term.Search(t.searchQuery)
		t.searchLast = t.searchQuery
	}
}

func (a *app) closeTerminalSearch(t *shellTab) {
	if t == nil {
		return
	}
	t.searchOpen = false
	t.searchFocus = false
	t.searchLast = ""
	t.searchStatus = terminal.SearchStatus{}
	if t.term != nil {
		t.term.EndSearch()
	}
	a.panelFocus = "terminal"
}

func (a *app) terminalSearchBar(c *ui.Context, p palette, t *shellTab) {
	if !t.searchOpen {
		return
	}
	ui.Row(c).FillWidth().Height(32).Shrink(0).Padding(0, 8).Gap(6).
		Background(p.card.Mix(p.wash, 0.5)).BorderWidth(0, 0, 1, 0).BorderColor(p.edge).
		AlignItems(ui.Center).Children(func() {
		input := ui.TextInput(c.Key(t), &t.searchQuery).Width(240).Height(24).Padding(2, 6).
			Placeholder("搜索终端输出…").Label("搜索终端输出")
		if t.searchFocus {
			input.Focus()
			t.searchFocus = false
		}
		if t.searchQuery != t.searchLast {
			t.searchLast = t.searchQuery
			if t.searchQuery == "" {
				t.term.EndSearch()
				t.searchStatus = terminal.SearchStatus{}
			} else {
				t.term.Search(t.searchQuery)
			}
		}
		if input.Shortcut(ui.Shift, ui.KeyEnter) {
			t.term.SearchPrevious()
		} else if input.Submitted() {
			t.term.SearchNext()
		}
		if input.Shortcut(0, ui.KeyEscape) {
			a.closeTerminalSearch(t)
			return
		}
		if t.searchQuery != "" {
			statusText := "无匹配"
			if t.searchStatus.Total > 0 {
				statusText = fmt.Sprintf("%d / %d", t.searchStatus.Selected, t.searchStatus.Total)
			} else if t.searchStatus.Searching {
				statusText = "搜索中…"
			}
			ui.Text(c, statusText).FontSize(11).TextColor(p.muted).FontFeatures("tnum")
		}
		if smallIconButton(c, arrowUpIcon, "上一个匹配", p) && t.searchQuery != "" {
			t.term.SearchPrevious()
		}
		if smallIconButton(c, arrowDownIcon, "下一个匹配", p) && t.searchQuery != "" {
			t.term.SearchNext()
		}
		ui.Spacer(c)
		if smallIconButton(c, xIcon, "关闭终端搜索", p) {
			a.closeTerminalSearch(t)
		}
	})
}

func (a *app) terminalPane(c *ui.Context, t *shellTab) {
	p := a.colors()
	ui.Column(c).Fill().MinHeight(0).Children(func() {
		a.terminalSearchBar(c, p, t)
		view := terminal.View(c.Key(t), t.term).FillWidth().Grow(1).MinHeight(0)
		if a.panelFocus == "terminal" && !t.searchOpen {
			if t == a.currentTerminal() {
				view.Focus()
			}
		} else if view.Focused() && t != a.currentTerminal() {
			a.termSelected = slices.Index(a.terms, t)
		}
	})
}

// parseTerminalLink extracts a file path and optional 1-based line and column
// from a clicked terminal token. URLs (http/https/mailto/file schemes) return
// ok=false so the terminal falls back to opening them in the system browser.
func parseTerminalLink(raw string) (path string, line, col int, ok bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", 0, 0, false
	}
	lower := strings.ToLower(s)
	for _, scheme := range []string{"http://", "https://", "mailto:", "ftp://", "ssh://", "file://"} {
		if strings.HasPrefix(lower, scheme) {
			return "", 0, 0, false
		}
	}
	s = strings.Trim(s, `"'()[]<>`)
	if s == "" {
		return "", 0, 0, false
	}
	// Strip optional :line or :line:col suffix (preserving Windows drive letter like C:\foo).
	rest := s
	if idx := strings.LastIndexByte(rest, ':'); idx > 1 {
		if n, err := strconv.Atoi(rest[idx+1:]); err == nil && n > 0 {
			before := rest[:idx]
			if idx2 := strings.LastIndexByte(before, ':'); idx2 > 1 {
				if n2, err2 := strconv.Atoi(before[idx2+1:]); err2 == nil && n2 > 0 {
					return before[:idx2], n2, n, true
				}
			}
			return before, n, 0, true
		}
	}
	return rest, 0, 0, true
}

func (a *app) openTerminalLink(tab *shellTab, raw string) bool {
	target, line, col, ok := parseTerminalLink(raw)
	if !ok {
		return false
	}
	baseDir := a.root
	if tab != nil {
		if tab.term != nil {
			if cwd := strings.TrimSpace(tab.term.Dir()); cwd != "" {
				baseDir = cwd
			}
		}
		if baseDir == "" && tab.dir != "" {
			baseDir = tab.dir
		}
	}
	if a.connection == nil {
		if strings.HasPrefix(target, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				target = filepath.Join(home, target[2:])
			}
		}
		if !filepath.IsAbs(target) && baseDir != "" {
			target = filepath.Join(baseDir, target)
		}
		info, err := os.Stat(target)
		if err != nil || info.IsDir() {
			return false
		}
		a.openFileLine(target, line, col)
		return true
	}
	// Remote environment: resolve relative paths against baseDir/root and open via backend.
	resolved := target
	if !strings.HasPrefix(resolved, "/") && baseDir != "" {
		resolved = a.joinPath(baseDir, resolved)
	}
	a.openFileLine(resolved, line, col)
	return true
}

func (a *app) splitTerminal() {
	current := a.currentTerminal()
	if current == nil {
		a.message, a.messageKind = "请先打开一个终端。", "info"
		return
	}
	if pair := current.split; pair != nil {
		pair.left.split, pair.right.split = nil, nil
		a.showTerminal()
		return
	}
	a.startTerminal(nil, "", current)
}

func (a *app) newTerminal() {
	a.startTerminal(nil, "", nil)
}

// startTerminalInDir launches a new shell session starting in dir.
func (a *app) startTerminalInDir(dir string) {
	if strings.TrimSpace(dir) == "" {
		a.newTerminal()
		return
	}
	a.startTerminalAt(nil, "", nil, dir)
}

// Programs get their own PTY. No script is pasted into a user's existing
// prompt, which might be running a command or be in a different directory.
func (a *app) startTerminal(argv []string, name string, beside *shellTab) {
	a.startTerminalAt(argv, name, beside, a.root)
}

func (a *app) startTerminalAt(argv []string, name string, beside *shellTab, dir string) {
	if !a.requireProject() {
		return
	}
	if dir == "" {
		dir = a.root
	}
	a.showTerminal()
	generation, project, mode := a.generation, a.projectCtx, a.terminalTheme
	tab := &shellTab{name: name, dir: dir, script: len(argv) > 0}
	opts := terminal.Options{
		Command: argv, Dir: dir, ShellIntegration: len(argv) == 0,
		Theme:        terminalColors(mode),
		Padding:      terminal.Padding{X: 12, Y: 8},
		Font:         terminal.Font{Family: a.fontFamilyName(), Size: a.fontSize},
		CopyOnSelect: terminal.CopyOnSelectClipboard,
		OnSearch: func(s terminal.SearchStatus) {
			tab.searchStatus = s
		},
		OpenLink: func(link string) bool {
			return a.openTerminalLink(tab, link)
		},
		OnKey: func(mods ui.Modifiers, key ui.Key) bool {
			if mods == ui.Cmd && key == ui.KeyF {
				tab.searchOpen = true
				tab.searchFocus = true
				if tab.searchQuery != "" && tab.term != nil {
					tab.term.Search(tab.searchQuery)
					tab.searchLast = tab.searchQuery
				}
				return true
			}
			if tab.searchOpen && mods == 0 && key == ui.KeyEscape {
				a.closeTerminalSearch(tab)
				return true
			}
			return false
		},
	}
	var remote core.Connection
	connected := false
	if a.connection != nil {
		remote = *a.connection
		remote.Root = dir
		opts.Dir, opts.ShellIntegration = "", false
		connected = remote.Kind == core.KindDocker || (remote.Kind == core.KindSSH && remote.Auth != "")
		if !connected {
			command, err := remote.TerminalCommand(argv...)
			if err != nil {
				a.report(err)
				return
			}
			opts.Command = append([]string{command.Program}, command.Args...)
		}
	}
	go func() {
		if connected {
			ctx, cancel := context.WithTimeout(project, 20*time.Second)
			conn, err := remote.TerminalConn(ctx, argv...)
			cancel()
			if err != nil {
				a.update(func() {
					if generation == a.generation {
						a.report(err)
					}
				})
				return
			}
			opts.Conn = conn
		}
		if project.Err() != nil {
			if opts.Conn != nil {
				opts.Conn.Close()
			}
			return
		}
		t, err := terminal.New(opts)
		if err != nil && opts.Conn != nil {
			opts.Conn.Close()
		}
		dispose := func() {
			if t != nil {
				t.Close()
			}
		}
		a.update(func() {
			if generation != a.generation || project.Err() != nil ||
				beside != nil && (!slices.Contains(a.terms, beside) || beside.split != nil) {
				dispose()
				return
			}
			if err != nil {
				a.report(err)
				return
			}
			if mode != a.terminalTheme {
				t.SetTheme(terminalColors(a.terminalTheme), nil)
			}
			tab.term = t
			if tab.name == "" {
				a.shellNumber++
				tab.name = fmt.Sprintf("shell %d", a.shellNumber)
			}
			a.terms = append(a.terms, tab)
			if beside != nil {
				pair := &terminalPair{left: beside, right: tab, share: 50}
				beside.split, tab.split = pair, pair
			}
			a.selectTerminal(len(a.terms) - 1)
		}, dispose)
	}()
}

func (a *app) closeTerminal(index int) {
	if index < 0 || index >= len(a.terms) {
		return
	}
	tab := a.terms[index]
	if pair := tab.split; pair != nil {
		pair.left.split, pair.right.split = nil, nil
		if index == a.termSelected {
			other := pair.left
			if tab == other {
				other = pair.right
			}
			a.termSelected = slices.Index(a.terms, other)
		}
	}
	tab.term.Close()
	a.terms = slices.Delete(a.terms, index, index+1)
	a.selectTerminal(selectionAfterClose(a.termSelected, index, len(a.terms)))
}
