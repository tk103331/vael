package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Resolve Python inside the terminal's project directory, including over SSH,
// WSL or Docker. Pass the filename as $1, never as part of the shell program.
const projectPython = `for env in .venv venv; do
    if [ -x "$env/bin/python" ] && [ -f "$env/bin/python" ]; then
        export VIRTUAL_ENV="$PWD/$env"
        export PATH="$VIRTUAL_ENV/bin:$PATH"
        unset PYTHONHOME
        exec "$VIRTUAL_ENV/bin/python" "$1"
    fi
done
if command -v python3 >/dev/null 2>&1; then exec python3 "$1"; fi
exec python "$1"`

func scriptKind(tab *fileTab) string {
	if tab == nil || tab.state == nil || tab.view != viewText || tab.diff != nil || tab.commitDiff != nil {
		return ""
	}
	switch strings.ToLower(filepath.Ext(tab.path)) {
	case ".py", ".pyw":
		return "python"
	case ".ps1":
		return "pwsh"
	case ".bash", ".zsh", ".fish":
		return strings.ToLower(filepath.Ext(tab.path)[1:])
	case ".sh":
		return "sh"
	}
	return ""
}

// Recognize common shell shebangs without evaluating flags, assignments or
// arbitrary interpreter paths from the file itself.
func shellInterpreter(firstLine string) string {
	if line, ok := strings.CutPrefix(firstLine, "#!"); ok {
		words := strings.Fields(line)
		if len(words) > 1 && filepath.Base(words[0]) == "env" {
			words = words[1:]
		}
		if len(words) > 0 {
			switch name := filepath.Base(words[0]); name {
			case "sh", "bash", "zsh", "dash", "ksh", "fish":
				return name
			}
		}
	}
	return "sh"
}

func scriptCommand(tab *fileTab, root string, windows bool) []string {
	kind := scriptKind(tab)
	switch kind {
	case "":
		return nil
	case "python":
		if !windows {
			return []string{"/bin/sh", "-c", projectPython, "vael-python", tab.path}
		}
		for _, dir := range []string{".venv", "venv"} {
			python := filepath.Join(root, dir, "Scripts", "python.exe")
			if info, err := os.Stat(python); err == nil && info.Mode().IsRegular() {
				return []string{python, tab.path}
			}
		}
		if _, err := exec.LookPath("py.exe"); err == nil {
			return []string{"py.exe", "-3", tab.path}
		}
	case "pwsh":
		if windows {
			if _, err := exec.LookPath("pwsh.exe"); err != nil {
				kind = "powershell.exe"
			}
		}
		return []string{kind, "-NoProfile", "-File", tab.path}
	case "sh":
		kind = shellInterpreter(tab.state.Buffer.Line(0))
	}
	return []string{kind, tab.path}
}

func (a *app) runCurrentScript() {
	a.runScript(a.active())
}

func (a *app) runScript(tab *fileTab) {
	if !a.requireProject() {
		return
	}
	if scriptKind(tab) == "" {
		a.message, a.messageKind = "请先打开 Python 或 Shell 脚本。", "info"
		return
	}
	if tab.saving {
		a.message, a.messageKind = "脚本正在保存，请稍后重试。", "info"
		return
	}
	if a.stale[tab.path] != "" || len(a.conflictOf(tab)) != 0 {
		a.message, a.messageKind = "请先解决文件冲突，再运行脚本。", "error"
		return
	}
	generation, path, state := a.generation, tab.path, tab.state
	valid := func() bool {
		return a.generation == generation && a.tabForPath(path) == tab && tab.state == state && scriptKind(tab) != ""
	}
	run := func() {
		if !valid() || tab.state.Buffer.Modified() || a.stale[path] != "" {
			return
		}
		argv := scriptCommand(tab, a.root, a.connection == nil && runtime.GOOS == "windows")
		a.startTerminal(argv, "运行 · "+filepath.Base(path), nil)
	}
	if !tab.state.Buffer.Modified() {
		// The watcher may not have delivered an external edit yet. Compare
		// against the original bytes, preserving CRLF and mixed line endings.
		ctx, backend := a.projectCtx, a.backend
		version, original := tab.state.Buffer.Version(), tab.original
		go func() {
			text, err := backend.Read(ctx, path)
			a.update(func() {
				if ctx.Err() != nil || !valid() || tab.state.Buffer.Version() != version {
					return
				}
				if err != nil {
					a.report(err)
					return
				}
				if text != original {
					a.stale[path] = "脚本已在磁盘上更改，请重新加载后再运行。"
					a.message, a.messageKind = a.stale[path], "error"
					return
				}
				run()
			})
		}()
		return
	}
	a.confirm = &confirmation{"保存并运行脚本？", "将保存“" + filepath.Base(path) + "”并在新的项目终端中运行。", func() {
		if valid() {
			a.saveTabThen(tab, run)
		}
	}}
}
