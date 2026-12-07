package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Devcontainer is what a devcontainer.json asks for: the image or the
// build of the container, its workspace, and the ports to forward.
type Devcontainer struct {
	Path            string
	Root            string
	Name            string
	Image           string
	Dockerfile      string
	Context         string
	ComposeFiles    []string
	Service         string
	WorkspaceFolder string
	RemoteUser      string
	ForwardPorts    []int
	ContainerEnv    map[string]string
	RemoteEnv       map[string]string
	RunArgs         []string
	// WorkspaceMount replaces the default mount of the project into the
	// container; Mounts add the others. PostCreate runs when the container
	// is first made, and PostStart every time it starts.
	WorkspaceMount string
	Mounts         []string
	PostCreate     []string
	PostStart      []string
}

// FindDevcontainer reads the devcontainer of a project, if it has one.
func FindDevcontainer(root string) (*Devcontainer, error) {
	for _, name := range []string{
		filepath.Join(".devcontainer", "devcontainer.json"),
		".devcontainer.json",
	} {
		path := filepath.Join(root, name)
		data, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		config, err := ParseDevcontainer(path, data)
		if err != nil {
			return nil, err
		}
		config.Root = root
		return config, nil
	}
	return nil, os.ErrNotExist
}

// ParseDevcontainer reads a devcontainer.json, which may carry comments and
// trailing commas as the format allows.
func ParseDevcontainer(path string, data []byte) (*Devcontainer, error) {
	var raw struct {
		Name              string            `json:"name"`
		Image             string            `json:"image"`
		Build             json.RawMessage   `json:"build"`
		DockerComposeFile json.RawMessage   `json:"dockerComposeFile"`
		Service           string            `json:"service"`
		WorkspaceFolder   string            `json:"workspaceFolder"`
		RemoteUser        string            `json:"remoteUser"`
		ForwardPorts      []json.RawMessage `json:"forwardPorts"`
		AppPort           json.RawMessage   `json:"appPort"`
		ContainerEnv      map[string]string `json:"containerEnv"`
		RemoteEnv         map[string]string `json:"remoteEnv"`
		RunArgs           []string          `json:"runArgs"`
		WorkspaceMount    string            `json:"workspaceMount"`
		Mounts            json.RawMessage   `json:"mounts"`
		PostCreateCommand json.RawMessage   `json:"postCreateCommand"`
		PostStartCommand  json.RawMessage   `json:"postStartCommand"`
	}
	if err := json.Unmarshal(stripJSONComments(data), &raw); err != nil {
		return nil, fmt.Errorf("devcontainer.json 无法解析：%w", err)
	}
	config := &Devcontainer{
		Path: path, Name: raw.Name, Image: strings.TrimSpace(raw.Image),
		Service: strings.TrimSpace(raw.Service), WorkspaceFolder: strings.TrimSpace(raw.WorkspaceFolder),
		RemoteUser: strings.TrimSpace(raw.RemoteUser), ContainerEnv: raw.ContainerEnv,
		RemoteEnv: raw.RemoteEnv, RunArgs: raw.RunArgs, WorkspaceMount: strings.TrimSpace(raw.WorkspaceMount),
		Mounts:     devcontainerMounts(raw.Mounts),
		PostCreate: devcontainerCommands(raw.PostCreateCommand),
		PostStart:  devcontainerCommands(raw.PostStartCommand),
	}
	if len(raw.Build) > 0 {
		var object struct {
			Dockerfile string `json:"dockerfile"`
			Context    string `json:"context"`
		}
		var text string
		if json.Unmarshal(raw.Build, &object) == nil && (object.Dockerfile != "" || object.Context != "") {
			config.Dockerfile = strings.TrimSpace(object.Dockerfile)
			config.Context = strings.TrimSpace(object.Context)
		} else if json.Unmarshal(raw.Build, &text) == nil {
			config.Dockerfile = strings.TrimSpace(text)
		}
	}
	if len(raw.DockerComposeFile) > 0 {
		var one string
		var many []string
		if json.Unmarshal(raw.DockerComposeFile, &one) == nil {
			config.ComposeFiles = []string{one}
		} else if json.Unmarshal(raw.DockerComposeFile, &many) == nil {
			config.ComposeFiles = many
		}
	}
	config.ForwardPorts = parseDevcontainerPorts(raw.ForwardPorts)
	if len(raw.AppPort) > 0 {
		var port int
		var text string
		if json.Unmarshal(raw.AppPort, &port) == nil && port > 0 {
			config.ForwardPorts = append(config.ForwardPorts, port)
		} else if json.Unmarshal(raw.AppPort, &text) == nil {
			if number := portOfMapping(text); number > 0 {
				config.ForwardPorts = append(config.ForwardPorts, number)
			}
		}
	}
	config.ForwardPorts = uniquePorts(config.ForwardPorts)
	if config.Image == "" && config.Dockerfile == "" && len(config.ComposeFiles) == 0 {
		return nil, errors.New("devcontainer.json 需要 image、build 或 dockerComposeFile")
	}
	return config, nil
}

// DefaultWorkspaceFolder is where the project is mounted when the config
// does not say, with the devcontainer's variables filled in.
func (d *Devcontainer) DefaultWorkspaceFolder() string {
	root := d.Root
	if root == "" {
		root = filepath.Dir(filepath.Dir(d.Path))
	}
	folder := d.WorkspaceFolder
	if folder == "" {
		folder = "/workspaces/" + filepath.Base(root)
	}
	return d.Expand(folder, root, folder)
}

// Expand fills the devcontainer variables of a text: the two workspace
// folders and their names, the local environment, and the container's.
func (d *Devcontainer) Expand(text, localRoot, containerFolder string) string {
	return devcontainerVariable.ReplaceAllStringFunc(text, func(match string) string {
		name := strings.TrimSuffix(strings.TrimPrefix(match, "${"), "}")
		switch name {
		case "localWorkspaceFolder":
			return localRoot
		case "containerWorkspaceFolder":
			return containerFolder
		case "localWorkspaceFolderBasename":
			return filepath.Base(localRoot)
		case "containerWorkspaceFolderBasename":
			return filepath.Base(containerFolder)
		}
		if value, ok := strings.CutPrefix(name, "localEnv:"); ok {
			return os.Getenv(value)
		}
		if value, ok := strings.CutPrefix(name, "containerEnv:"); ok {
			return d.ContainerEnv[value]
		}
		return match
	})
}

var devcontainerVariable = regexp.MustCompile(`\$\{[^}]+\}`)

// devcontainerCommands reads a command of a devcontainer: a shell command,
// an argument list, or named commands.
func devcontainerCommands(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		if text = strings.TrimSpace(text); text != "" {
			return []string{text}
		}
		return nil
	}
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		if len(list) == 0 {
			return nil
		}
		quoted := make([]string, len(list))
		for i, argument := range list {
			quoted[i] = devcontainerQuote(argument)
		}
		return []string{strings.Join(quoted, " ")}
	}
	var named map[string]json.RawMessage
	if json.Unmarshal(raw, &named) == nil {
		keys := make([]string, 0, len(named))
		for key := range named {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		var commands []string
		for _, key := range keys {
			commands = append(commands, devcontainerCommands(named[key])...)
		}
		return commands
	}
	return nil
}

func devcontainerQuote(argument string) string {
	return "'" + strings.ReplaceAll(argument, "'", `'"'"'`) + "'"
}

// devcontainerMounts reads the mounts of a devcontainer: strings as Docker
// mount options, or objects of type, source and target.
func devcontainerMounts(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var one string
	if json.Unmarshal(raw, &one) == nil {
		if one = strings.TrimSpace(one); one != "" {
			return []string{one}
		}
		return nil
	}
	var values []json.RawMessage
	if json.Unmarshal(raw, &values) != nil {
		return nil
	}
	var mounts []string
	for _, value := range values {
		var text string
		if json.Unmarshal(value, &text) == nil {
			if text = strings.TrimSpace(text); text != "" {
				mounts = append(mounts, text)
			}
			continue
		}
		var object struct {
			Type, Source, Target string
			ReadOnly             bool `json:"readOnly"`
		}
		if json.Unmarshal(value, &object) != nil || object.Target == "" {
			continue
		}
		parts := []string{}
		if object.Type != "" {
			parts = append(parts, "type="+object.Type)
		}
		if object.Source != "" {
			parts = append(parts, "source="+object.Source)
		}
		parts = append(parts, "target="+object.Target)
		if object.ReadOnly {
			parts = append(parts, "readonly")
		}
		mounts = append(mounts, strings.Join(parts, ","))
	}
	return mounts
}

func parseDevcontainerPorts(values []json.RawMessage) []int {
	var ports []int
	for _, value := range values {
		var number int
		var text string
		if json.Unmarshal(value, &number) == nil && number > 0 {
			ports = append(ports, number)
			continue
		}
		if json.Unmarshal(value, &text) == nil {
			if number := portOfMapping(text); number > 0 {
				ports = append(ports, number)
			}
		}
	}
	return ports
}

// portOfMapping reads the container port of "8080", "host:container", or
// "host:ip:container".
func portOfMapping(value string) int {
	parts := strings.Split(strings.TrimSpace(value), ":")
	if len(parts) == 0 {
		return 0
	}
	number, err := strconv.Atoi(strings.TrimSpace(parts[len(parts)-1]))
	if err != nil || number <= 0 || number > 65535 {
		return 0
	}
	return number
}

func uniquePorts(ports []int) []int {
	seen := map[int]bool{}
	result := make([]int, 0, len(ports))
	for _, port := range ports {
		if port <= 0 || port > 65535 || seen[port] {
			continue
		}
		seen[port] = true
		result = append(result, port)
	}
	return result
}

// stripJSONComments removes // and /* */ comments and trailing commas, which
// devcontainer.json allows and encoding/json does not.
func stripJSONComments(data []byte) []byte {
	result := make([]byte, 0, len(data))
	inString, escaped := false, false
	for i := 0; i < len(data); i++ {
		ch := data[i]
		if inString {
			result = append(result, ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
			}
			continue
		}
		switch {
		case ch == '"':
			inString = true
			result = append(result, ch)
		case ch == '/' && i+1 < len(data) && data[i+1] == '/':
			for i < len(data) && data[i] != '\n' {
				i++
			}
			if i < len(data) {
				result = append(result, '\n')
			}
		case ch == '/' && i+1 < len(data) && data[i+1] == '*':
			i += 2
			for i+1 < len(data) && !(data[i] == '*' && data[i+1] == '/') {
				i++
			}
			i++
		default:
			result = append(result, ch)
		}
	}
	return removeTrailingCommas(result)
}

func removeTrailingCommas(data []byte) []byte {
	result := make([]byte, 0, len(data))
	inString, escaped := false, false
	for i := 0; i < len(data); i++ {
		ch := data[i]
		if inString {
			result = append(result, ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
			}
			continue
		}
		if ch == '"' {
			inString = true
			result = append(result, ch)
			continue
		}
		if ch == ',' {
			j := i + 1
			for j < len(data) && (data[j] == ' ' || data[j] == '\t' || data[j] == '\r' || data[j] == '\n') {
				j++
			}
			if j < len(data) && (data[j] == '}' || data[j] == ']') {
				continue
			}
		}
		result = append(result, ch)
	}
	return result
}
