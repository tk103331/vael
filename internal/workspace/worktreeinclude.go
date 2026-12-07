package workspace

import (
	"path/filepath"
	"regexp"
	"strings"
)

// WorktreeIncludes reads the patterns of a .worktreeinclude file: one
// gitignore-style pattern a line, blank lines and comments left out.
func WorktreeIncludes(text string) []string {
	var patterns []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		patterns = append(patterns, line)
	}
	return patterns
}

// MatchWorktreeInclude says whether a project-relative file belongs to the
// files a worktree copies, the last pattern that matches winning as in
// .gitignore.
func MatchWorktreeInclude(patterns []string, path string) bool {
	path = strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(path)), "./")
	matched := false
	for _, pattern := range patterns {
		negated := strings.HasPrefix(pattern, "!")
		if negated {
			pattern = strings.TrimPrefix(pattern, "!")
		}
		if pattern == "" {
			continue
		}
		if matchIncludePattern(pattern, path) {
			matched = !negated
		}
	}
	return matched
}

// matchIncludePattern matches one gitignore-style pattern against a path,
// supporting *, ?, **, character classes and a trailing slash for folders.
func matchIncludePattern(pattern, path string) bool {
	pattern = filepath.ToSlash(strings.TrimSpace(pattern))
	anchored := strings.HasPrefix(pattern, "/")
	dirOnly := strings.HasSuffix(pattern, "/")
	pattern = strings.Trim(pattern, "/")
	if pattern == "" {
		return false
	}
	// A pattern with no slash matches a name at any depth, as gitignore
	// does.
	if !anchored && !strings.Contains(pattern, "/") {
		pattern = "**/" + pattern
	}
	var expression strings.Builder
	expression.WriteString("^")
	for i := 0; i < len(pattern); {
		switch {
		case pattern[i] == '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				i += 2
				if i < len(pattern) && pattern[i] == '/' {
					i++
					expression.WriteString("(?:.*/)?")
				} else {
					expression.WriteString(".*")
				}
			} else {
				i++
				expression.WriteString("[^/]*")
			}
		case pattern[i] == '?':
			i++
			expression.WriteString("[^/]")
		case pattern[i] == '[':
			end := strings.IndexByte(pattern[i:], ']')
			if end < 0 {
				i++
				expression.WriteString(`\[`)
				continue
			}
			class := pattern[i : i+end+1]
			if strings.HasPrefix(class, "[!") {
				class = "[^" + class[2:]
			}
			expression.WriteString(class)
			i += end + 1
		default:
			expression.WriteString(regexp.QuoteMeta(string(pattern[i])))
			i++
		}
	}
	if dirOnly {
		expression.WriteString("/.*")
	}
	expression.WriteString("$")
	matched, err := regexp.MatchString(expression.String(), path)
	return err == nil && matched
}
