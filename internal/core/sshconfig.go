package core

import (
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// sshHostConfig is what the user's ~/.ssh/config says of a host: the name
// it stands for, the user and port, the key, and the jump host.
type sshHostConfig struct {
	HostName, User, IdentityFile, ProxyJump string
	Port                                    int
}

// resolveSSHConfig reads ~/.ssh/config the way ssh does for a host alias:
// the first value of each option wins, matching blocks before others, with
// Host patterns and their negations.
func resolveSSHConfig(alias string) sshHostConfig {
	result := sshHostConfig{}
	if alias == "" {
		return result
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return result
	}
	data := sshConfigText(home, filepath.Join(home, ".ssh", "config"), 0)
	if data == "" {
		return result
	}
	values := map[string]string{}
	var patterns []string
	matches := func() bool {
		if len(patterns) == 0 {
			return true
		}
		matched := false
		for _, pattern := range patterns {
			negated := strings.HasPrefix(pattern, "!")
			if negated {
				pattern = strings.TrimPrefix(pattern, "!")
			}
			ok, err := path.Match(pattern, alias)
			if err != nil || !ok {
				continue
			}
			if negated {
				return false
			}
			matched = true
		}
		return matched
	}
	for _, raw := range strings.Split(data, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value := "", ""
		if fields := strings.Fields(line); len(fields) > 0 {
			key = strings.ToLower(fields[0])
			value = strings.TrimSpace(strings.TrimPrefix(line, fields[0]))
		}
		if i := strings.IndexByte(line, '='); i > 0 && !strings.Contains(line[:i], " ") && !strings.Contains(line[:i], "\t") {
			key = strings.ToLower(strings.TrimSpace(line[:i]))
			value = strings.TrimSpace(line[i+1:])
		}
		value = strings.Trim(value, "\"'")
		switch key {
		case "host":
			patterns = strings.Fields(value)
			continue
		case "match":
			patterns = sshMatchPatterns(value)
			continue
		}
		if !matches() {
			continue
		}
		if _, seen := values[key]; seen {
			continue
		}
		values[key] = value
	}
	result.HostName = values["hostname"]
	result.User = values["user"]
	if port, err := strconv.Atoi(values["port"]); err == nil && port > 0 && port < 65536 {
		result.Port = port
	}
	result.IdentityFile = expandSSHPath(values["identityfile"], home, alias, result.User)
	if jump := strings.TrimSpace(values["proxyjump"]); jump != "" && !strings.EqualFold(jump, "none") {
		result.ProxyJump = jump
	}
	return result
}

// expandSSHPath fills the tokens ssh puts in an IdentityFile: the local
// home, the host alias and the user.
func expandSSHPath(value, home, alias, user string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	value = strings.ReplaceAll(value, "%d", home)
	value = strings.ReplaceAll(value, "%h", alias)
	value = strings.ReplaceAll(value, "%r", user)
	if strings.HasPrefix(value, "~/") {
		value = filepath.Join(home, value[2:])
	}
	return value
}

// sshMatchPatterns reads the conditions of a Match: all, and host patterns
// (or originalhost). A Match that names other conditions is not applied.
func sshMatchPatterns(value string) []string {
	fields := strings.Fields(value)
	if len(fields) == 0 {
		return []string{"!*"}
	}
	switch strings.ToLower(fields[0]) {
	case "all":
		return nil
	case "host", "originalhost":
		var patterns []string
		for _, field := range fields[1:] {
			switch strings.ToLower(field) {
			case "user", "localuser", "exec", "tagged", "final", "canonical":
				return []string{"!*"}
			}
			patterns = append(patterns, field)
		}
		if len(patterns) == 0 {
			return []string{"!*"}
		}
		return patterns
	default:
		return []string{"!*"}
	}
}

// sshConfigText reads a config file, with the files an Include names put
// where the Include is, as ssh does. A file that cannot be read is left
// out.
func sshConfigText(home, name string, depth int) string {
	if depth > 10 {
		return ""
	}
	data, err := os.ReadFile(name)
	if err != nil {
		return ""
	}
	var result strings.Builder
	for _, raw := range strings.Split(string(data), "\n") {
		fields := strings.Fields(raw)
		if len(fields) >= 2 && strings.EqualFold(fields[0], "include") {
			pattern := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), fields[0]))
			pattern = strings.Trim(pattern, "\"'")
			if strings.HasPrefix(pattern, "~/") {
				pattern = filepath.Join(home, pattern[2:])
			} else if !filepath.IsAbs(pattern) {
				pattern = filepath.Join(home, ".ssh", pattern)
			}
			for _, match := range globSSHConfig(pattern) {
				result.WriteString(sshConfigText(home, match, depth+1))
				result.WriteString("\n")
			}
			continue
		}
		result.WriteString(raw)
		result.WriteString("\n")
	}
	return result.String()
}

func globSSHConfig(pattern string) []string {
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil
	}
	return matches
}

// sshAlias is the host of a target, without its user, for the config.
func sshAlias(target string) string {
	_, host := splitSSHUser(target)
	return host
}
