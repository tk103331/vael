package main

import (
	"path/filepath"
	"strings"

	"vael/internal/workspace"
)

// lspInstall installs the external tool contributed by an LSP plugin in the
// active project environment, using the plugin's declared command or package.
func lspInstallCommand(install *workspace.PluginDebuggerInstall, goos string) string {
	if install == nil {
		return ""
	}
	if install.Command != "" {
		return install.Command
	}
	var fallback string
	for _, item := range install.Commands {
		if item.OS == goos {
			return item.Command
		}
		if item.OS == "" {
			fallback = item.Command
		}
	}
	return fallback
}

func (a *app) lspInstall(server lspServer) {
	if a.lspInstallBusy != "" {
		a.message = "正在安装 " + a.lspInstallBusy
		return
	}
	if server.Install == nil {
		return
	}
	if !a.requireProject() {
		return
	}
	goos, _ := a.registryPlatform()
	command := lspInstallCommand(server.Install, goos)
	if command == "" && server.Install.Download == nil {
		a.message, a.messageKind = "没有适用于当前环境的安装步骤", "error"
		return
	}
	a.lspInstallBusy = server.Language
	env, generation, ctx := a.toolEnvironment(), a.generation, a.projectCtx
	program, args := splitCommand(server.Command)
	adapter := dapAdapter{
		Type: "lsp-" + server.Language, Command: filepath.Base(program),
		Install: &dapInstall{Command: command, Download: server.Install.Download},
	}
	go func() {
		info, _, err := env.installTool(ctx, adapter)
		a.update(func() {
			if generation != a.generation {
				a.lspInstallBusy = ""
				return
			}
			a.lspInstallBusy = ""
			a.environmentInfo = info
			if err != nil {
				a.message, a.messageKind = "安装 "+server.Name+" 失败："+firstLine(err.Error(), 180), "error"
				return
			}
			if adapter.Install.Download != nil {
				if command, ok := a.lspCmd[server.Language]; ok && command != nil {
					path := env.toolPath(info, adapter)
					*command = strings.TrimSpace(strings.Join(append([]string{path}, args...), " "))
				}
				a.applyLSPSettings()
			}
			if session := a.lsps[server.Language]; session != nil {
				session.stop()
				delete(a.lsps, server.Language)
			}
			a.lspSessionFor(server.Language)
			a.message, a.messageKind = "已安装 "+server.Name, "success"
		})
	}()
}
