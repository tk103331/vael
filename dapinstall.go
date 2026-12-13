package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"vael/internal/core"
)

// Installing the tool of a debugger: the command a debugger says installs it, run
// in the project, or the package it says, downloaded where the editor keeps its
// tools and unpacked there. The adapter is then started from the tool, on the port
// the editor chose. Vael installs nothing a debugger does not say to install, and
// nothing that is not the package its SHA-256 names.

// Capture the target on the UI thread. A background probe or install must
// keep using the same core, project and tool directory across project changes.
type toolEnvironment struct {
	backend              *core.Client
	root, file, toolsDir string
}

func (a *app) toolEnvironment() toolEnvironment {
	env := toolEnvironment{backend: a.backend, root: a.root}
	if a.connection == nil {
		env.toolsDir = a.toolsDir
	}
	if tab := a.active(); tab != nil {
		env.file = tab.path
	}
	return env
}

// dapInstalls are the adapters whose tool the editor may install.
func (a *app) dapInstalls() []dapAdapter {
	var adapters []dapAdapter
	for _, adapter := range a.dapAdapters() {
		if adapter.Install != nil && (adapter.Install.Command != "" || adapter.Install.Download != nil) {
			adapters = append(adapters, adapter)
		}
	}
	return adapters
}

// dapInstall runs what installs the tool of an adapter, in the project, and says
// how it went. The work is done off the editor's goroutine; the panel stays live.
func (a *app) dapInstall(adapter dapAdapter) {
	if a.debugInstallBusy != "" {
		a.message = "正在安装 " + a.debugInstallBusy
		return
	}
	if adapter.Install == nil {
		a.message = adapter.Name + " 没有说怎么安装"
		return
	}
	if !a.requireProject() {
		return
	}
	a.debugInstallBusy = adapter.Type
	env, generation, ctx := a.toolEnvironment(), a.generation, a.projectCtx
	a.debugSay("安装 " + adapter.Name + "：" + dapInstallLabel(adapter))
	go func() {
		info, output, err := env.installTool(ctx, adapter)
		a.update(func() {
			if generation != a.generation {
				a.debugInstallBusy = ""
				return
			}
			a.debugInstallBusy = ""
			a.environmentInfo = info
			if lines := strings.TrimSpace(output); lines != "" {
				for _, line := range strings.Split(lines, "\n") {
					a.debugSay(line)
				}
			}
			if err != nil {
				a.message, a.messageKind = "安装 "+adapter.Name+" 失败："+firstLine(err.Error(), 200), "error"
				a.debugSay("安装失败：" + err.Error())
				return
			}
			a.message, a.messageKind = "已安装 "+adapter.Name+"，按 F5 再试", "success"
			if adapter.Install.Download != nil {
				a.dapToolInstalled[adapter.Type] = true
			}
			a.debugSay("已安装 " + adapter.Name)
			a.debugInstallOpen = false
		})
	}()
}

// Both language servers and debug adapters install in the target environment.
func (env toolEnvironment) installTool(ctx context.Context, adapter dapAdapter) (core.Info, string, error) {
	if env.backend == nil {
		return core.Info{}, "", errors.New("没有工作环境")
	}
	info, err := env.backend.Info(ctx)
	if err != nil {
		return info, "", err
	}
	if adapter.Install.Download != nil {
		output, err := env.downloadTool(ctx, info, adapter)
		return info, output, err
	}
	if adapter.Install.Command == "" {
		return info, "", errors.New("没有可执行的安装步骤")
	}
	result, err := env.backend.Run(ctx, env.root, adapter.Install.Command, 10*time.Minute)
	if err == nil && result.Code != 0 {
		err = fmt.Errorf("命令以 %d 退出", result.Code)
	}
	return info, result.Output, err
}

// downloadTool verifies the package locally before writing it through the core.
func (env toolEnvironment) downloadTool(ctx context.Context, info core.Info, adapter dapAdapter) (string, error) {
	download := adapter.Install.Download
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if info.Home == "" {
		return "", errors.New("目标环境没有 home 目录")
	}
	url := env.expandToolURL(download.URL, info)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Vael")
	resp, err := (&http.Client{Timeout: 10 * time.Minute}).Do(req)
	if err != nil {
		return "", fmt.Errorf("下载失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载失败：%s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
	if err != nil {
		return "", fmt.Errorf("下载失败：%w", err)
	}
	if !verifySHA(data, download.SHA256) {
		return "", errors.New("下载的包校验失败（SHA-256 不符）")
	}
	dir := env.toolsRoot(info, adapter.Type)
	kind := download.Archive
	if kind == "" {
		kind = pluginPackageKind(data)
	}
	if kind != "" {
		temp, err := os.MkdirTemp("", "vael-dap-tool-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(temp)
		if err := extractPluginPackage(data, kind, temp); err != nil {
			return "", err
		}
		err = filepath.Walk(temp, func(local string, entry os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || entry.Mode()&os.ModeSymlink != 0 {
				return nil
			}
			rel, err := filepath.Rel(temp, local)
			if err != nil {
				return err
			}
			body, err := os.ReadFile(local)
			if err != nil {
				return err
			}
			remote := filepath.ToSlash(filepath.Join(dir, rel))
			mode := entry.Mode().Perm()
			bin := download.Bin
			if bin == "" {
				bin = filepath.Base(adapter.Command)
			}
			if filepath.Clean(rel) == filepath.Clean(filepath.FromSlash(bin)) {
				mode |= 0o111
			}
			return env.backend.WriteBytes(ctx, remote, body, mode)
		})
		if err != nil {
			return "", err
		}
	} else {
		bin := download.Bin
		if strings.TrimSpace(bin) == "" {
			bin = filepath.Base(adapter.Command)
			if bin == "" || bin == "." {
				return "", errors.New("下载的文件没有名字，调试器也没有说 bin")
			}
		}
		path := filepath.ToSlash(filepath.Join(dir, filepath.FromSlash(bin)))
		if err := env.backend.WriteBytes(ctx, path, data, 0o755); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("已下载 %s，%d 字节", url, len(data)), nil
}

func (env toolEnvironment) expandToolURL(url string, info core.Info) string {
	goos, arch := info.OS, info.Arch
	if goos == "" {
		goos = runtime.GOOS
	}
	if arch == "" {
		arch = runtime.GOARCH
	}
	replacements := []string{
		"${os}", goos,
		"${GOOS}", goos,
		"${arch}", arch,
		"${GOARCH}", arch,
	}
	for i := 0; i+1 < len(replacements); i += 2 {
		url = strings.ReplaceAll(url, replacements[i], replacements[i+1])
	}
	return env.expand(url)
}

// dapInstallLabel is what installing the tool of an adapter says.
func dapInstallLabel(adapter dapAdapter) string {
	if adapter.Install == nil {
		return ""
	}
	if adapter.Install.Label != "" {
		return adapter.Install.Label
	}
	if adapter.Install.Command != "" {
		return adapter.Install.Command
	}
	return "下载 " + adapter.Install.Download.URL
}

// dapToolState is what the panel says of the tool of an adapter.
func (a *app) dapToolState(adapter dapAdapter) string {
	if a.dapToolInstalled[adapter.Type] {
		return "已安装"
	}
	if a.debugInstallBusy == adapter.Type {
		return "安装中…"
	}
	return ""
}

func (a *app) refreshDAPToolStates() {
	if a.backend == nil {
		return
	}
	env, generation, ctx := a.toolEnvironment(), a.generation, a.projectCtx
	adapters := a.dapAdapters()
	go func() {
		info, err := env.backend.Info(ctx)
		installed := map[string]bool{}
		if err == nil {
			for _, adapter := range adapters {
				path := env.toolPath(info, adapter)
				if path == "" {
					continue
				}
				file, statErr := env.backend.Stat(ctx, path)
				installed[adapter.Type] = statErr == nil && !file.Directory
			}
		}
		a.update(func() {
			if generation != a.generation {
				return
			}
			if err == nil {
				a.environmentInfo = info
			}
			a.dapToolInstalled = installed
		})
	}()
}

func (env toolEnvironment) toolsRoot(info core.Info, adapterType string) string {
	if env.toolsDir != "" {
		return filepath.ToSlash(filepath.Join(env.toolsDir, adapterType))
	}
	return filepath.ToSlash(filepath.Join(info.Home, ".local", "share", "vael", "tools", adapterType))
}

func (env toolEnvironment) toolPath(info core.Info, adapter dapAdapter) string {
	if info.Home == "" || adapter.Install == nil || adapter.Install.Download == nil {
		return ""
	}
	bin := adapter.Install.Download.Bin
	if strings.TrimSpace(bin) == "" {
		bin = filepath.Base(adapter.Command)
	}
	if bin == "" || bin == "." {
		return ""
	}
	return filepath.ToSlash(filepath.Join(env.toolsRoot(info, adapter.Type), filepath.FromSlash(bin)))
}

// dapInstallView is the list of the tools the editor may install, in the panel of
// no session, and after a session did not start for want of its adapter.
func (a *app) dapInstallView(c *ui.Context, p palette) {
	adapters := a.dapInstalls()
	if len(adapters) == 0 {
		return
	}
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c, "调试工具").FontSize(11).FontWeight(600).TextColor(p.text)
		for _, adapter := range adapters {
			adapter := adapter
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					ui.Text(c, adapter.Name).FontSize(11.5).TextColor(p.text).
						SingleLine().Ellipsis("…")
					ui.Text(c, dapInstallLabel(adapter)).FontSize(9.5).TextColor(p.muted).
						SingleLine().Ellipsis("…")
				})
				if state := a.dapToolState(adapter); state != "" {
					ui.Text(c, state).FontSize(9.5).TextColor(p.muted)
				}
				if quiet(c, "安装", false, p) && a.debugInstallBusy == "" {
					a.dapInstall(adapter)
				}
			})
		}
	})
}

// dapWriteLaunchJSON writes the launch.json the adapters offer, for a project that
// brings none.
func (a *app) dapWriteLaunchJSON() {
	if !a.requireProject() {
		return
	}
	path := a.joinPath(a.root, filepath.FromSlash(launchJSON))
	data := a.dapLaunchJSON()
	generation := a.generation
	backend, ctx := a.backend, a.projectCtx
	go func() {
		_, statErr := backend.Stat(ctx, path)
		var err error
		if statErr == nil {
			err = fmt.Errorf("已有 %s，请直接编辑", launchJSON)
		} else if core.ErrorCode(statErr) != core.CodeNotFound {
			err = statErr
		} else {
			err = backend.WriteFile(ctx, path, string(data))
		}
		a.update(func() {
			if generation != a.generation {
				return
			}
			if err != nil {
				if strings.HasPrefix(err.Error(), "已有 ") {
					a.message = err.Error()
					return
				}
				a.report(err)
				return
			}
			a.message, a.messageKind = "已生成 "+launchJSON, "success"
			a.loadDAPConfigs()
			a.openFile(path)
		})
	}()
}
