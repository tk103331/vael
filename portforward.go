package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"vael/internal/core"
	"vael/internal/workspace"
)

// portForward carries a port of the environment to the local machine: a
// browser or a tool here reaches a server that runs in the container or on
// the remote host.
type portForward struct {
	LocalPort  int
	RemoteHost string
	RemotePort int
	Err        string
	listener   net.Listener
	cancel     context.CancelFunc
}

func (a *app) addPortForward(localPort int, host string, remotePort int) error {
	if a.backend == nil || a.connection == nil {
		return fmt.Errorf("端口转发需要远程或 Docker 环境")
	}
	if remotePort <= 0 || remotePort > 65535 {
		return fmt.Errorf("远程端口无效")
	}
	if localPort < 0 || localPort > 65535 {
		return fmt.Errorf("本地端口无效")
	}
	host = strings.TrimSpace(host)
	if host == "" {
		host = "127.0.0.1"
	}
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(localPort)))
	if err != nil {
		return fmt.Errorf("本地端口无法监听：%w", err)
	}
	ctx, cancel := context.WithCancel(a.projectCtx)
	forward := &portForward{
		LocalPort:  listener.Addr().(*net.TCPAddr).Port,
		RemoteHost: host, RemotePort: remotePort, listener: listener, cancel: cancel,
	}
	a.forwards = append(a.forwards, forward)
	go a.servePortForward(ctx, a.backend, forward)
	return nil
}

func (a *app) servePortForward(ctx context.Context, backend *core.Client, forward *portForward) {
	for {
		client, err := forward.listener.Accept()
		if err != nil {
			return
		}
		go a.pipePortForward(ctx, backend, forward, client)
	}
}

func (a *app) pipePortForward(ctx context.Context, backend *core.Client, forward *portForward, client net.Conn) {
	remote, err := backend.Forward(ctx, forward.RemoteHost, forward.RemotePort)
	if err != nil {
		_ = client.Close()
		a.update(func() {
			if ctx.Err() == nil && forward.Err != err.Error() {
				forward.Err = err.Error()
			}
		})
		return
	}
	a.update(func() {
		if ctx.Err() == nil {
			forward.Err = ""
		}
	})
	defer client.Close()
	defer remote.Close()
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(remote, client)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(client, remote)
		done <- struct{}{}
	}()
	<-done
}

func (forward *portForward) close() {
	if forward.cancel != nil {
		forward.cancel()
	}
	if forward.listener != nil {
		_ = forward.listener.Close()
	}
}

func (a *app) stopPortForward(forward *portForward) {
	for i, item := range a.forwards {
		if item == forward {
			forward.close()
			a.forwards = append(a.forwards[:i], a.forwards[i+1:]...)
			break
		}
	}
}

func (a *app) closeAllForwards() {
	for _, forward := range a.forwards {
		forward.close()
	}
	a.forwards = nil
}

func (a *app) applyPendingForwards() {
	ports := a.pendingForwardPorts
	a.pendingForwardPorts = nil
	for _, port := range ports {
		if err := a.addPortForward(0, "127.0.0.1", port); err != nil {
			a.message, a.messageKind = fmt.Sprintf("端口 %d 转发失败：%v", port, err), "error"
			return
		}
	}
}

// restoreForwards brings back the ports a saved session carried to this
// machine, when the same project opens in the same environment. A port
// taken by another program is left out, without a word.
func (a *app) restoreForwards() {
	pending := a.pendingForwards
	a.pendingForwards = nil
	if a.connection == nil || a.backend == nil {
		return
	}
	for _, spec := range pending {
		if spec.RemotePort <= 0 || !sameRoot(spec.Root, a.root) {
			continue
		}
		if spec.Kind != a.connection.Kind || spec.Target != a.connection.Target ||
			spec.DockerHost != a.connection.DockerHost {
			continue
		}
		if a.forwardExists(spec) {
			continue
		}
		_ = a.addPortForward(spec.LocalPort, spec.RemoteHost, spec.RemotePort)
	}
}

func (a *app) forwardExists(spec workspace.PortForward) bool {
	for _, forward := range a.forwards {
		if forward.LocalPort == spec.LocalPort && forward.RemotePort == spec.RemotePort &&
			forward.RemoteHost == spec.RemoteHost {
			return true
		}
	}
	return false
}

func sameRoot(a, b string) bool {
	return strings.TrimSuffix(strings.TrimSpace(a), "/") == strings.TrimSuffix(strings.TrimSpace(b), "/")
}

func (a *app) portForwardView(c *ui.Context, p palette) {
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Gap(6).Padding(8).Children(func() {
		if a.connection == nil {
			ui.Text(c, "连接 Docker 容器或远程主机后，可以在这里转发它的端口。").FontSize(11).TextColor(p.muted)
			return
		}
		ui.Row(c).FillWidth().Wrap().Gap(4).Children(func() {
			var local, remote ui.Element
			ui.Row(c).Grow(1).MinWidth(120).MaxWidth(218).Gap(4).AlignItems(ui.Center).Children(func() {
				local = ui.TextInput(c, &a.forwardLocal).Grow(1).MinWidth(0).Height(28).Padding(2, 5).Placeholder("本地").Label("本地端口").Tooltip("本地端口留空时自动分配")
				ui.Text(c, "→").FontSize(11).TextColor(p.muted)
				remote = ui.TextInput(c, &a.forwardRemote).Grow(1).MinWidth(0).Height(28).Padding(2, 5).Placeholder("远程").Label("远程端口")
				a.panelInput(c, "ports", remote)
			})
			ui.Row(c).Grow(1).MinWidth(120).MaxWidth(304).Gap(4).Children(func() {
				host := ui.TextInput(c, &a.forwardHost).Grow(1).MinWidth(0).Height(28).Padding(2, 5).Placeholder("127.0.0.1").Label("远程主机").Tooltip("目标环境中的主机，默认为 127.0.0.1")
				add := ui.PrimaryButton(c, "添加").Height(28).Padding(0, 7).Label("添加").Disabled(a.disconnected || strings.TrimSpace(a.forwardRemote) == "")
				if !a.disconnected && (add.Clicked() || local.Submitted() || remote.Submitted() || host.Submitted()) {
					a.addForwardFromInputs()
				}
			})
		})
		ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				for _, forward := range a.forwards {
					forward := forward
					ui.Row(c).FillWidth().Gap(6).Padding(7).Background(p.card).Radius(6).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							title := fmt.Sprintf("127.0.0.1:%d  →  %s:%d", forward.LocalPort, forward.RemoteHost, forward.RemotePort)
							ui.Text(c, title).Tooltip(title).TruncateMiddle().Font("monospace").FontSize(11).TextColor(p.text).SingleLine().Ellipsis("…")
							if forward.Err != "" {
								ui.Text(c, forward.Err).Tooltip(forward.Err).FontSize(10).TextColor(p.warn).SingleLine().Ellipsis("…")
							}
						})
						if quietRow(c, "停止", false, p).Label("停止转发 " + itoa(forward.LocalPort)).Clicked() {
							a.stopPortForward(forward)
						}
					})
				}
				if len(a.forwards) == 0 {
					ui.Text(c, "本地端口留空时自动分配。").FontSize(11).TextColor(p.muted)
				}
			})
		})
	})
}

func (a *app) addForwardFromInputs() {
	remote, err := strconv.Atoi(strings.TrimSpace(a.forwardRemote))
	if err != nil || remote <= 0 || remote > 65535 {
		a.message, a.messageKind = "请输入有效的远程端口", "error"
		return
	}
	local := 0
	if text := strings.TrimSpace(a.forwardLocal); text != "" {
		number, parseErr := strconv.Atoi(text)
		if parseErr != nil || number <= 0 || number > 65535 {
			a.message, a.messageKind = "请输入有效的本地端口", "error"
			return
		}
		local = number
	}
	if err := a.addPortForward(local, a.forwardHost, remote); err != nil {
		a.message, a.messageKind = err.Error(), "error"
		return
	}
	a.forwardLocal, a.forwardRemote = "", ""
}
