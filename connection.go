package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"vael/internal/core"
	"vael/internal/workspace"
)

// connectionProblem says what keeps a remote connection from opening: an
// empty target or path, a port that is not one, or an address the
// connection refuses.
func connectionProblem(c core.Connection, portText string) string {
	if c.Kind == "" {
		return ""
	}
	switch c.Kind {
	case core.KindSSH:
		if strings.TrimSpace(c.Target) == "" {
			return "请输入 SSH 用户名@主机"
		}
	case core.KindDocker:
		if strings.TrimSpace(c.Target) == "" {
			return "请选择运行中的容器"
		}
	case core.KindWSL:
	default:
		return "未知的连接方式"
	}
	if strings.TrimSpace(c.Root) == "" {
		return "请输入目标环境中的项目路径"
	}
	if !strings.HasPrefix(c.Root, "/") {
		return "项目路径需要是以 / 开头的绝对路径"
	}
	if c.Kind == core.KindSSH {
		if portText = strings.TrimSpace(portText); portText != "" {
			port, err := strconv.Atoi(portText)
			if err != nil || port <= 0 || port > 65535 {
				return "SSH 端口需要是 1 到 65535 之间的数字"
			}
		}
	}
	if err := c.Validate(); err != nil {
		return err.Error()
	}
	return ""
}

// connectionChoice is a saved environment or a recent project the
// connection dialog can fill itself from.
type connectionChoice struct {
	label   string
	env     workspace.Environment
	profile bool
}

func (a *app) connectionChoices() []connectionChoice {
	seen := map[string]bool{}
	var choices []connectionChoice
	add := func(env workspace.Environment, profile bool) {
		if env.Kind == "" || seen[env.Key()] || len(choices) >= 12 {
			return
		}
		seen[env.Key()] = true
		prefix := "最近"
		if profile {
			prefix = "已保存"
		}
		choices = append(choices, connectionChoice{
			label: prefix + " · " + env.Label(), env: env, profile: profile,
		})
	}
	for _, profile := range a.environments.Profiles {
		add(profile, true)
	}
	for _, recent := range a.environments.Recent {
		add(recent, false)
	}
	return choices
}

// applyConnectionChoice fills the connection dialog from a saved
// environment or a recent project.
func (a *app) applyConnectionChoice(label string) {
	config := a.connectionPrompt
	if config == nil {
		return
	}
	for _, choice := range a.connectionChoices() {
		if choice.label != label {
			continue
		}
		env := choice.env
		config.Kind, config.Target, config.Root, config.Binary = env.Kind, env.Target, env.Root, env.Binary
		config.Auth, config.KeyPath, config.DockerHost = env.Auth, env.KeyPath, env.DockerHost
		config.ProxyJump, config.Port = env.ProxyJump, env.Port
		config.Password = ""
		a.connectionPort = ""
		if env.Port > 0 {
			a.connectionPort = strconv.Itoa(env.Port)
		}
		a.profileName = ""
		if choice.profile {
			a.profileName = env.Name
		}
		a.connectionFail = ""
		return
	}
}

func (a *app) joinPath(root, name string) string {
	if a.connection != nil {
		return path.Join(root, name)
	}
	return filepath.Join(root, name)
}
func (a *app) relativePath(root, name string) (string, error) {
	if a.connection != nil {
		prefix := strings.TrimSuffix(root, "/") + "/"
		if strings.HasPrefix(name, prefix) {
			return strings.TrimPrefix(name, prefix), nil
		}
		return "", fmt.Errorf("outside project")
	}
	return filepath.Rel(root, name)
}
func (a *app) showConnectionPrompt() {
	c := core.Connection{Kind: core.KindSSH, Root: "/home", Binary: ""}
	if a.connection != nil {
		c = *a.connection
	}
	if c.Kind == core.KindSSH && c.Auth == "" {
		c.Auth = "key"
	}
	a.connectionPrompt = &c
	a.profileName = ""
	a.connectionPort = ""
	a.connectionPick, a.connectionFail, a.connectionStep = "", "", ""
	if c.Port > 0 {
		a.connectionPort = strconv.Itoa(c.Port)
	}
}
func (a *app) connectEnvironment(c core.Connection, discard ...bool) {
	if c.Kind == core.KindSSH && c.Auth == "password" && c.Password == "" {
		if password, err := mygo.Secrets.Service("Vael SSH").Get(sshCredentialKey(c)); err == nil {
			c.Password = string(password)
		} else {
			a.connectionPrompt = &c
			a.report(fmt.Errorf("请输入该 SSH 连接的密码"))
			return
		}
	}
	if err := c.Validate(); err != nil {
		a.report(err)
		return
	}
	if a.dirty() && len(discard) == 0 {
		a.confirm = &confirmation{"切换工作环境？", "切换会关闭当前文件和终端，未保存的修改会丢失。", func() { a.connectEnvironment(c, true) }}
		return
	}
	a.connectionFail, a.connectionStep = "", "准备连接…"
	version, ctx := a.beginConnection()
	edits := a.captureEdits()
	step := func(text string) {
		a.update(func() {
			if version == a.connectionVersion {
				a.connectionStep = text
			}
		})
	}
	go func() {
		var backend *core.Client
		var err error
		var info core.FileInfo
		var environment core.Info
		// Install or verify the core built for the target environment before
		// starting it.
		local := core.LocalCorePath()
		step("安装核心…")
		installed, installErr := c.EnsureCore(ctx, local)
		if installErr != nil {
			err = installErr
		} else if c.Binary == "" {
			c.Binary = installed
		}
		if err == nil {
			step("启动核心…")
			backend, err = core.Connect(ctx, c)
		}
		if err == nil {
			step("打开项目…")
			environment, _ = backend.Info(ctx)
			info, err = backend.Stat(ctx, c.Root)
			if err == nil && !info.Directory {
				err = fmt.Errorf("目标项目不是文件夹")
			}
		}
		a.update(func() {
			if version != a.connectionVersion {
				if backend != nil {
					backend.Close()
				}
				return
			}
			a.finishConnection()
			a.connectionStep = ""
			if err != nil {
				a.connectionFail = err.Error()
				if backend != nil {
					backend.Close()
				}
				a.report(err)
				return
			}
			a.connectionFail = ""
			c.Root = info.Path
			open := func() {
				a.connectionPrompt = nil
				if c.Kind == core.KindSSH && c.Auth == "password" && c.Password != "" {
					if err := mygo.Secrets.Service("Vael SSH").Set(sshCredentialKey(c), []byte(c.Password)); err != nil {
						a.report(fmt.Errorf("连接已建立，但密码未能存入系统凭据库：%w", err))
					}
				}
				a.useProject(backend, &c, info.Path)
				a.environmentInfo = environment
			}
			// A user may have continued typing while the connection was starting.
			if a.newEditsSince(edits) {
				backend.Close()
				a.confirm = &confirmation{"切换工作环境？", "连接过程中有文件被修改。切换会丢弃未保存的修改。", func() { a.connectEnvironment(c, true) }}
			} else {
				open()
			}
		}, func() {
			if backend != nil {
				backend.Close()
			}
		})
	}()
}

func sshCredentialKey(c core.Connection) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s:%d", c.Target, c.Port)))
	return "ssh-" + hex.EncodeToString(sum[:16])
}

func (a *app) refreshDockerContainers(host string) {
	if a.dockerContainersLoading && a.dockerContainersHost == host {
		return
	}
	a.dockerContainersHost = host
	a.dockerContainersLoading = true
	a.dockerContainersError = ""
	a.dockerContainersVersion++
	version := a.dockerContainersVersion
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		containers, err := core.ListDockerContainers(ctx, host)
		a.update(func() {
			if version != a.dockerContainersVersion || a.connectionPrompt == nil || a.connectionPrompt.Kind != core.KindDocker || a.connectionPrompt.DockerHost != host {
				return
			}
			a.dockerContainersLoading = false
			if err != nil {
				a.dockerContainersError = err.Error()
				return
			}
			a.dockerContainers = containers
		}, nil)
	}()
}

func (a *app) connectionDialog(c *ui.Context, p palette) {
	if a.connectionPrompt == nil {
		return
	}
	config := a.connectionPrompt
	open := true
	ui.Modal(c, &open, func() {
		ui.Scroll(c).FillWidth().MaxHeight(640).Children(func() {
			ui.Column(c).Width(500).Padding(22).Gap(14).Children(func() {
				ui.Text(c, "连接工作环境").FontSize(18).FontWeight(650)
				if quiet(c, "已保存的环境与最近项目", false, p) {
					open = false
					a.connectionPrompt = nil
					a.settingsOpen = true
					a.settingsSection = settingsEnv
				}
				ui.Row(c).Gap(6).Children(func() {
					kinds := []string{"ssh", "docker"}
					if runtime.GOOS == "windows" {
						kinds = []string{"ssh", "wsl", "docker"}
					}
					for _, kind := range kinds {
						if quiet(c, strings.ToUpper(kind), config.Kind == kind, p) && !a.connecting {
							config.Kind = kind
							config.Target = ""
						}
					}
				})
				if choices := a.connectionChoices(); len(choices) > 0 {
					options := make([]string, len(choices))
					for i, choice := range choices {
						options[i] = choice.label
					}
					if ui.Select(c, &a.connectionPick, options).FillWidth().
						Label("从已保存的环境或最近项目填入").Disabled(a.connecting).Changed() {
						a.applyConnectionChoice(a.connectionPick)
					}
				}
				if config.Kind == core.KindSSH {
					if port, err := strconv.Atoi(strings.TrimSpace(a.connectionPort)); err == nil && port > 0 && port < 65536 {
						config.Port = port
					} else if strings.TrimSpace(a.connectionPort) != "" {
						config.Port = 0
					}
				} else {
					config.Port = 0
				}
				targetLabel := "SSH 用户名@主机"
				hint := "SSH 支持密码和私钥认证；请先将主机指纹加入 ~/.ssh/known_hosts。"
				if config.Kind == "wsl" {
					targetLabel = "WSL 发行版（留空使用默认）"
					hint = "UI 运行在 Windows；核心运行在对应 WSL 发行版中。"
				}
				if config.Kind == "docker" {
					hint = "使用 Docker Go 客户端连接；Docker Host 留空时自动检测本机配置。"
				}
				if config.Kind != "docker" {
					ui.Text(c, targetLabel).FontSize(12).TextColor(p.muted)
					ui.TextInput(c, &config.Target).FillWidth().ReadOnly(a.connecting).Label("环境目标")
				}
				if config.Kind == core.KindSSH {
					ui.Row(c).Gap(6).Children(func() {
						for _, auth := range []string{"key", "password"} {
							label, selected := "密钥", config.Auth == auth
							if auth == "password" {
								label = "密码"
							}
							if quiet(c, label, selected, p) && !a.connecting {
								config.Auth = auth
							}
						}
					})
					if config.Auth == "password" {
						ui.TextInput(c, &config.Password).FillWidth().Password().Label("SSH 密码").ReadOnly(a.connecting)
					} else {
						ui.TextInput(c, &config.KeyPath).FillWidth().Placeholder("留空自动检测 ~/.ssh 密钥").Label("私钥文件路径").ReadOnly(a.connecting)
					}
					ui.TextInput(c, &config.ProxyJump).FillWidth().
						Placeholder("留空直连；例如 user@bastion 或 bastion:2222").Label("跳板机（ProxyJump）").
						ReadOnly(a.connecting)
					ui.Row(c).FillWidth().Gap(8).Children(func() {
						ui.Text(c, "端口").FontSize(12).TextColor(p.muted)
						ui.TextInput(c, &a.connectionPort).Width(90).Placeholder("默认").Label("SSH 端口").ReadOnly(a.connecting)
						ui.Spacer(c)
					})
				}
				if config.Kind == core.KindDocker {
					ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "Docker Host（留空自动检测）").FontSize(12).TextColor(p.muted)
						ui.Spacer(c)
						if quietRow(c, "刷新容器", false, p).Disabled(a.connecting || a.dockerContainersLoading).Clicked() {
							a.refreshDockerContainers(config.DockerHost)
						}
					})
					ui.TextInput(c, &config.DockerHost).FillWidth().Placeholder("自动检测本机 Docker").Label("Docker Host").ReadOnly(a.connecting)
					if a.dockerContainersHost != config.DockerHost {
						a.refreshDockerContainers(config.DockerHost)
					}
					if a.dockerContainersLoading {
						ui.Text(c, "正在读取运行中的容器…").FontSize(11).TextColor(p.muted)
					} else if a.dockerContainersError != "" {
						ui.Text(c, a.dockerContainersError).FontSize(11).TextColor(p.danger)
					} else if len(a.dockerContainers) == 0 {
						ui.Text(c, "没有运行中的容器").FontSize(11).TextColor(p.muted)
					} else {
						options := make([]string, 0, len(a.dockerContainers))
						selected := ""
						for _, item := range a.dockerContainers {
							label := item.Name + "  ·  " + item.ID + "  ·  " + item.Image
							options = append(options, label)
							if config.Target == item.ID || config.Target == item.Name {
								selected = label
							}
						}
						if ui.Select(c, &selected, options).FillWidth().Label("运行中的容器").Disabled(a.connecting).Changed() {
							for i, label := range options {
								if label == selected {
									config.Target = a.dockerContainers[i].ID
									break
								}
							}
						}
					}
				}
				ui.Text(c, "目标环境中的项目绝对路径").FontSize(12).TextColor(p.muted)
				ui.TextInput(c, &config.Root).FillWidth().ReadOnly(a.connecting).Label("环境项目路径")
				ui.Text(c, "目标环境中的核心程序").FontSize(12).TextColor(p.muted)
				ui.TextInput(c, &config.Binary).FillWidth().Placeholder("留空则自动安装").Label("核心程序路径").ReadOnly(a.connecting)
				ui.TextInput(c, &a.profileName).FillWidth().Placeholder("配置名称（可选）").Label("连接配置名称").ReadOnly(a.connecting)
				problem := connectionProblem(*config, a.connectionPort)
				if ui.Button(c, "保存连接配置").Disabled(a.connecting || problem != "").Clicked() {
					a.saveConnectionProfile(*config)
				}
				if a.connecting {
					step := a.connectionStep
					if step == "" {
						step = "正在连接…"
					}
					ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Size(8, 8).Radius(4).Background(p.accent)
						ui.Text(c, step).FontSize(11).TextColor(p.accent)
					})
				} else if a.connectionFail != "" {
					ui.Text(c, "连接失败："+a.connectionFail).FontSize(11).TextColor(p.danger)
				} else if problem != "" {
					ui.Text(c, problem).FontSize(11).TextColor(p.danger)
				}
				ui.Text(c, hint).FontSize(11).TextColor(p.muted)
				ui.Text(c, "连接时会按目标系统和架构安装匹配的 vael-core；目标环境还需 Git。").FontSize(11).TextColor(p.muted)
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					if ui.Button(c, "打开本地项目").Disabled(a.connecting).Clicked() {
						open = false
						a.chooseProject()
					}
					ui.Spacer(c)
					if ui.Button(c, "取消").Clicked() {
						open = false
					}
					label := "连接"
					if a.connecting {
						label = "正在连接…"
					}
					if ui.PrimaryButton(c, label).Disabled(a.connecting || problem != "").Clicked() {
						a.connectEnvironment(*config)
					}
				})
			})
		})
	})
	if !open {
		a.cancelConnection()
		a.connectionPrompt = nil
	}
}
