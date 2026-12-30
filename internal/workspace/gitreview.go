package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// GitPatch carries the exact diff shown to the user. Only ordinary text
// modifications get a token for partial staging. File creation, mode changes,
// renames, submodules and deletions need the whole-file action.
type GitPatch struct {
	Data  []byte
	Token string
}

var regularIndex = regexp.MustCompile(`(?m)^index [0-9a-f]+\.\.[0-9a-f]+ 100(644|755)$`)

func ReadGitPatch(ctx context.Context, root string, change Change, staged bool) (GitPatch, error) {
	if len(change.Code) != 2 || change.Conflicted() || !filepath.IsLocal(change.Path) ||
		(change.Original != "" && !filepath.IsLocal(change.Original)) {
		return GitPatch{}, fmt.Errorf("无法读取此文件的差异")
	}
	args := []string{"-C", root, "--literal-pathspecs", "diff", "--no-ext-diff", "--no-textconv", "--no-color",
		"--full-index", "--src-prefix=a/", "--dst-prefix=b/", "--unified=3", "--submodule=short"}
	untracked := change.Code == "??"
	if untracked {
		info, err := os.Lstat(filepath.Join(root, change.Path))
		if err != nil {
			return GitPatch{}, err
		}
		if !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
			return GitPatch{}, fmt.Errorf("无法预览目录或特殊文件")
		}
		args = append(args, "--no-index", "--", "/dev/null", change.Path)
	} else {
		if staged {
			args = append(args, "--cached")
		}
		args = append(args, "-M", "--", change.Path)
		if staged && change.Original != "" {
			args = append(args, change.Original)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	var data patchBuffer
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &data, &stderr
	err := cmd.Run()
	if data.overflow {
		return GitPatch{}, fmt.Errorf("差异超过 8 MiB，无法预览")
	}
	// git diff --no-index returns 1 when the two sides differ.
	if err != nil && !(untracked && cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 1 && data.buf.Len() > 0) {
		if stderr.Len() > 0 {
			return GitPatch{}, fmt.Errorf("git: %s", strings.TrimSpace(stderr.String()))
		}
		return GitPatch{}, err
	}
	patch := GitPatch{Data: data.buf.Bytes()}
	header, _, hasHunk := bytes.Cut(patch.Data, []byte("\n@@ "))
	if hasHunk && regularIndex.Match(header) && utf8.Valid(patch.Data) && !bytes.Contains(patch.Data, []byte("\ndiff --git ")) &&
		(staged && change.Code[0] == 'M' || !staged && change.Code[1] == 'M') {
		patch.Token = fmt.Sprintf("%x", sha256.Sum256(patch.Data))
	}
	return patch, nil
}

// Keep large generated diffs out of memory and below the protocol frame limit.
type patchBuffer struct {
	buf      bytes.Buffer
	overflow bool
}

func (b *patchBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > MaxFileSize {
		b.overflow = true
		return 0, fmt.Errorf("差异过大")
	}
	return b.buf.Write(p)
}

var hunkHeader = regexp.MustCompile(`(?m)^@@ -([0-9]+)(?:,[0-9]+)? \+([0-9]+)(?:,[0-9]+)? @@`)

// Re-read the file on the host that owns the index. The UI names a hunk by
// its original line and cannot supply patch contents or a destination path.
func ApplyGitHunk(ctx context.Context, root string, change Change, staged bool, token string, line int) error {
	patch, err := ReadGitPatch(ctx, root, change, staged)
	if err != nil {
		return err
	}
	if token == "" || token != patch.Token {
		return fmt.Errorf("差异已变化，未修改暂存区。请刷新后重试。")
	}
	data := string(patch.Data)
	headers := hunkHeader.FindAllStringSubmatchIndex(data, -1)
	for i, h := range headers {
		oldStart, newStart := data[h[2]:h[3]], data[h[4]:h[5]]
		if oldStart != strconv.Itoa(line) {
			continue
		}
		// Excluding preceding hunks also excludes their line offsets. Anchor
		// both ranges to the index, even for repeated identical context.
		end := len(data)
		if i+1 < len(headers) {
			end = headers[i+1][0]
		}
		selected := data[:end]
		if i > 0 {
			header := data[:headers[0][0]]
			if staged {
				selected = header + "@@ -" + newStart + data[h[3]:end]
			} else {
				selected = header + data[h[0]:h[4]] + oldStart + data[h[5]:end]
			}
		}
		args := []string{"apply", "--cached", "--whitespace=nowarn"}
		if staged {
			args = append(args, "--reverse")
		}
		_, err = gitWithInput(ctx, root, selected, args...)
		return err
	}
	return fmt.Errorf("未找到所选差异块")
}

type LineCommit struct {
	Hash, Subject string
	Author        string
	Time          int64
}

// Use the editor snapshot so that inserting unsaved lines cannot shift blame
// onto another line. Git represents uncommitted lines by an all-zero object ID.
func BlameLine(ctx context.Context, root, path, text string, line int) (LineCommit, error) {
	if !filepath.IsLocal(path) || line < 1 {
		return LineCommit{}, fmt.Errorf("无效的文件或行号")
	}
	out, err := gitWithInput(ctx, root, text, "blame", "--porcelain", "--contents", "-", "-L", fmt.Sprintf("%d,%d", line, line), "--", path)
	if err != nil {
		return LineCommit{}, err
	}
	hash, _, ok := strings.Cut(out, " ")
	if !ok || (len(hash) != 40 && len(hash) != 64) {
		return LineCommit{}, fmt.Errorf("无法识别 Git 返回的提交")
	}
	if strings.Trim(hash, "0") == "" {
		return LineCommit{}, nil
	}
	var author string
	if _, rest, found := strings.Cut(out, "\nauthor "); found {
		author, _, _ = strings.Cut(rest, "\n")
	}
	var authorTime int64
	if _, rest, found := strings.Cut(out, "\nauthor-time "); found {
		ts, _, _ := strings.Cut(rest, "\n")
		authorTime, _ = strconv.ParseInt(strings.TrimSpace(ts), 10, 64)
	}
	_, rest, _ := strings.Cut(out, "\nsummary ")
	subject, _, _ := strings.Cut(rest, "\n")
	return LineCommit{Hash: hash, Subject: subject, Author: author, Time: authorTime}, nil
}
