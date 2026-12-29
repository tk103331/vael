package core

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

func (c Connection) sshClient(ctx context.Context) (*ssh.Client, error) {
	config, address, jump, err := c.sshConfig()
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: config.Timeout}
	var hops []*ssh.Client
	dial := func(address string) (net.Conn, error) {
		if len(hops) == 0 {
			return dialer.DialContext(ctx, "tcp", address)
		}
		return hops[len(hops)-1].Dial("tcp", address)
	}
	for _, spec := range proxyJumpList(jump) {
		jumpConfig, jumpAddress, err := c.proxyJumpConfig(spec)
		if err != nil {
			closeSSHHops(hops)
			return nil, err
		}
		jumpConn, err := dial(jumpAddress)
		if err != nil {
			closeSSHHops(hops)
			return nil, fmt.Errorf("连接跳板机失败：%w", err)
		}
		clientConn, chans, reqs, err := ssh.NewClientConn(jumpConn, jumpAddress, jumpConfig)
		if err != nil {
			jumpConn.Close()
			closeSSHHops(hops)
			return nil, fmt.Errorf("跳板机认证失败：%w", err)
		}
		hops = append(hops, ssh.NewClient(clientConn, chans, reqs))
	}
	conn, err := dial(address)
	if err != nil {
		closeSSHHops(hops)
		return nil, fmt.Errorf("经跳板机连接目标失败：%w", err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	clientConn, chans, reqs, err := ssh.NewClientConn(conn, address, config)
	if err != nil {
		conn.Close()
		closeSSHHops(hops)
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	client := ssh.NewClient(clientConn, chans, reqs)
	if len(hops) > 0 {
		go func() {
			_ = client.Wait()
			closeSSHHops(hops)
		}()
	}
	keepSSHAlive(client)
	return client, nil
}

func closeSSHHops(hops []*ssh.Client) {
	for _, hop := range hops {
		hop.Close()
	}
}

// sshConfig is how the connection to the target is made: its address, the
// authentication and host key checking of the target, and the jump hosts
// the user's config or the connection names.
func (c Connection) sshConfig() (*ssh.ClientConfig, string, string, error) {
	username, host, port, keyPath, jump := c.sshEndpoint()
	address := net.JoinHostPort(host, strconv.Itoa(port))
	auth, err := c.sshAuthFor(keyPath)
	if err != nil {
		return nil, "", "", err
	}
	callback, err := sshHostKeyCallback()
	if err != nil {
		return nil, "", "", err
	}
	return &ssh.ClientConfig{
		User: username, Auth: auth, HostKeyCallback: callback,
		Timeout: 15 * time.Second,
	}, address, jump, nil
}

// sshEndpoint is the target as the connection and ~/.ssh/config make it:
// the host name the alias stands for, the user and port, the key and the
// jump hosts. What the connection sets wins over the config.
func (c Connection) sshEndpoint() (username, host string, port int, keyPath, jump string) {
	resolved := resolveSSHConfig(sshAlias(c.Target))
	username, host = splitSSHUser(c.Target)
	if resolved.User != "" {
		username = resolved.User
	}
	if resolved.HostName != "" {
		host = resolved.HostName
	}
	port = c.Port
	if port == 0 {
		port = resolved.Port
	}
	if port == 0 {
		port = 22
	}
	keyPath = strings.TrimSpace(c.KeyPath)
	if keyPath == "" {
		keyPath = resolved.IdentityFile
	}
	jump = strings.TrimSpace(c.ProxyJump)
	if jump == "" {
		jump = resolved.ProxyJump
	}
	return username, host, port, keyPath, jump
}

func (c Connection) sshAuthFor(keyPath string) ([]ssh.AuthMethod, error) {
	if c.Auth == "password" {
		return []ssh.AuthMethod{ssh.Password(c.Password)}, nil
	}
	keyPath = strings.TrimSpace(keyPath)
	if keyPath == "" {
		if methods, ok := sshAgentAuth(); ok {
			return methods, nil
		}
		keyPath = defaultSSHKey()
	}
	if keyPath == "" {
		return nil, fmt.Errorf("没有可用的 SSH 密钥：请选择私钥路径，或启动 ssh-agent")
	}
	home, _ := os.UserHomeDir()
	keyPath = expandSSHPath(keyPath, home, sshAlias(c.Target), "")
	key, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("读取 SSH 私钥失败：%w", err)
	}
	signer, err := ssh.ParsePrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("解析 SSH 私钥失败：%w", err)
	}
	return []ssh.AuthMethod{ssh.PublicKeys(signer)}, nil
}

// defaultSSHKey is the key ssh would try without a config: the usual names
// of ~/.ssh.
func defaultSSHKey() string {
	home, _ := os.UserHomeDir()
	for _, name := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
		candidate := filepath.Join(home, ".ssh", name)
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return ""
}

// sshAgentAuth takes the keys ssh-agent holds, for a connection that names
// no key file.
func sshAgentAuth() ([]ssh.AuthMethod, bool) {
	socket := os.Getenv("SSH_AUTH_SOCK")
	if socket == "" {
		return nil, false
	}
	conn, err := net.Dial("unix", socket)
	if err != nil {
		return nil, false
	}
	client := agent.NewClient(conn)
	signers, err := client.Signers()
	if err != nil || len(signers) == 0 {
		conn.Close()
		return nil, false
	}
	return []ssh.AuthMethod{ssh.PublicKeys(signers...)}, true
}

func sshHostKeyCallback() (ssh.HostKeyCallback, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	verifyHost, err := knownhosts.New(filepath.Join(home, ".ssh", "known_hosts"))
	if err != nil {
		return nil, fmt.Errorf("读取 ~/.ssh/known_hosts 失败：%w", err)
	}
	return verifyHost, nil
}

// splitSSHUser reads user@host, using the user of this machine when there
// is no user.
func splitSSHUser(target string) (username, host string) {
	host = target
	if at := strings.LastIndex(host, "@"); at >= 0 {
		username, host = host[:at], host[at+1:]
	}
	if username == "" {
		if current, err := user.Current(); err == nil {
			username = current.Username
		}
	}
	return username, host
}

// proxyJumpList is the hops of an ssh -J list, in the order they are
// walked.
func proxyJumpList(jump string) []string {
	var hops []string
	for _, hop := range strings.Split(jump, ",") {
		if hop = strings.TrimSpace(hop); hop != "" {
			hops = append(hops, hop)
		}
	}
	return hops
}

// firstProxyJump is the first hop of an ssh -J list.
func firstProxyJump(jump string) string {
	hops := proxyJumpList(jump)
	if len(hops) == 0 {
		return ""
	}
	return hops[0]
}

// proxyJumpConfig makes the connection to a jump host: its name, user and
// port from ~/.ssh/config when it is an alias, and the key that config or
// the connection names.
func (c Connection) proxyJumpConfig(spec string) (*ssh.ClientConfig, string, error) {
	username, address, keyPath := proxyJumpEndpoint(spec)
	if keyPath == "" {
		keyPath = c.KeyPath
	}
	auth, err := c.sshAuthFor(keyPath)
	if err != nil {
		return nil, "", err
	}
	callback, err := sshHostKeyCallback()
	if err != nil {
		return nil, "", err
	}
	return &ssh.ClientConfig{
		User: username, Auth: auth, HostKeyCallback: callback,
		Timeout: 15 * time.Second,
	}, address, nil
}

// proxyJumpEndpoint resolves a hop of ssh -J: the name it stands for in the
// config, its user and its port.
func proxyJumpEndpoint(spec string) (username, address, keyPath string) {
	username, hostPart := splitSSHUser(spec)
	host, port := hostPart, ""
	if h, p, err := net.SplitHostPort(hostPart); err == nil {
		host, port = h, p
	}
	resolved := resolveSSHConfig(host)
	if resolved.User != "" {
		username = resolved.User
	}
	if resolved.HostName != "" {
		host = resolved.HostName
	}
	if port == "" && resolved.Port > 0 {
		port = strconv.Itoa(resolved.Port)
	}
	if port == "" {
		port = "22"
	}
	return username, net.JoinHostPort(host, port), resolved.IdentityFile
}

// keepSSHAlive asks the host to answer every so often, so that a connection
// that idles is not dropped by a router or a server's idle timeout.
func keepSSHAlive(client *ssh.Client) {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			if _, _, err := client.SendRequest("keepalive@openssh.com", true, nil); err != nil {
				return
			}
		}
	}()
}

func (c Connection) runSSH(ctx context.Context, command string, input io.Reader) (string, error) {
	client, err := c.sshClient(ctx)
	if err != nil {
		return "", err
	}
	defer client.Close()
	session, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()
	session.Stdin = input
	output, err := session.CombinedOutput(command)
	if err != nil {
		return string(output), fmt.Errorf("SSH 命令失败：%w\n%s", err, strings.TrimSpace(string(output)))
	}
	return string(output), nil
}

func (c Connection) sshCoreStream(ctx context.Context) (*Stream, *tailBuffer, error) {
	client, err := c.sshClient(ctx)
	if err != nil {
		return nil, nil, err
	}
	session, err := client.NewSession()
	if err != nil {
		client.Close()
		return nil, nil, err
	}
	stderr := &tailBuffer{}
	session.Stderr = stderr
	input, err := session.StdinPipe()
	if err != nil {
		session.Close()
		client.Close()
		return nil, nil, err
	}
	output, err := session.StdoutPipe()
	if err != nil {
		input.Close()
		session.Close()
		client.Close()
		return nil, nil, err
	}
	if err := session.Start(shellPath(c.corePath()) + " --stdio"); err != nil {
		input.Close()
		session.Close()
		client.Close()
		return nil, nil, err
	}
	stream := NewStream(input, io.NopCloser(output), func() error {
		_ = session.Close()
		return client.Close()
	})
	return stream, stderr, nil
}

type sshTerminalConn struct {
	client  *ssh.Client
	session *ssh.Session
	input   io.WriteCloser
	output  io.Reader
}

func (s *sshTerminalConn) Read(p []byte) (int, error)  { return s.output.Read(p) }
func (s *sshTerminalConn) Write(p []byte) (int, error) { return s.input.Write(p) }
func (s *sshTerminalConn) Resize(cols, rows int) error {
	return s.session.WindowChange(rows, cols)
}
func (s *sshTerminalConn) Close() error {
	_ = s.input.Close()
	err := s.session.Close()
	_ = s.client.Close()
	return err
}

func (c Connection) sshTerminal(ctx context.Context, argv []string) (io.ReadWriteCloser, error) {
	client, err := c.sshClient(ctx)
	if err != nil {
		return nil, err
	}
	session, err := client.NewSession()
	if err != nil {
		client.Close()
		return nil, err
	}
	if err := session.RequestPty("xterm-256color", 24, 80, ssh.TerminalModes{}); err != nil {
		session.Close()
		client.Close()
		return nil, err
	}
	input, err := session.StdinPipe()
	if err != nil {
		session.Close()
		client.Close()
		return nil, err
	}
	output, err := session.StdoutPipe()
	if err != nil {
		input.Close()
		session.Close()
		client.Close()
		return nil, err
	}
	if err := session.Start(c.sshTerminalCommand(argv)); err != nil {
		input.Close()
		session.Close()
		client.Close()
		return nil, err
	}
	return &sshTerminalConn{client: client, session: session, input: input, output: output}, nil
}
