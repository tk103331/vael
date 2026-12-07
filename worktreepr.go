package main

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"vael/internal/core"
)

// pullRequestInfo is what a worktree made from a pull or merge request
// knows before it is fetched: its number, and the refs that may name its
// head on the origin.
type pullRequestInfo struct {
	Number int
	Refs   []string
}

func (p pullRequestInfo) Directory() string { return fmt.Sprintf("pr-%d", p.Number) }

var pullRequestPath = regexp.MustCompile(`(?i)/(pull|pulls|merge_requests)/(\d+)`)
var pullRequestNumber = regexp.MustCompile(`(\d+)/?$`)

// parsePullRequest reads a pull or merge request from a number, a #number
// or an URL, and says which refs of origin may hold its head.
func parsePullRequest(input, origin string) (pullRequestInfo, error) {
	text := strings.TrimSpace(input)
	text = strings.TrimPrefix(text, "#")
	if text == "" {
		return pullRequestInfo{}, fmt.Errorf("请输入 PR/MR 编号或链接")
	}
	number := 0
	kind := ""
	if match := pullRequestPath.FindStringSubmatch(text); match != nil {
		number, _ = strconv.Atoi(match[2])
		if strings.EqualFold(match[1], "merge_requests") {
			kind = "merge"
		} else {
			kind = "pull"
		}
	} else if match := pullRequestNumber.FindStringSubmatch(text); match != nil {
		number, _ = strconv.Atoi(match[1])
	}
	if number <= 0 {
		return pullRequestInfo{}, fmt.Errorf("无法识别 PR/MR 编号")
	}
	var refs []string
	host := strings.ToLower(origin)
	switch {
	case kind == "merge":
		refs = []string{fmt.Sprintf("merge-requests/%d/head", number)}
	case kind == "pull":
		refs = []string{fmt.Sprintf("pull/%d/head", number)}
	case strings.Contains(host, "gitlab"):
		refs = []string{
			fmt.Sprintf("merge-requests/%d/head", number),
			fmt.Sprintf("pull/%d/head", number),
		}
	default:
		refs = []string{
			fmt.Sprintf("pull/%d/head", number),
			fmt.Sprintf("merge-requests/%d/head", number),
		}
	}
	return pullRequestInfo{Number: number, Refs: refs}, nil
}

// fetchPullRequest fetches the head of a pull or merge request from origin,
// leaving it in FETCH_HEAD for the worktree to check out.
func fetchPullRequest(ctx context.Context, backend *core.Client, root, input string) (pullRequestInfo, error) {
	origin, err := backend.Git(ctx, root, "remote", "get-url", "origin")
	if err != nil {
		return pullRequestInfo{}, fmt.Errorf("从 PR/MR 创建 Worktree 需要 origin 远程：%w", err)
	}
	request, err := parsePullRequest(input, strings.TrimSpace(origin))
	if err != nil {
		return request, err
	}
	var lastErr error
	for _, ref := range request.Refs {
		if _, err := backend.Git(ctx, root, "fetch", "--no-tags", "origin", ref); err == nil {
			return request, nil
		} else {
			lastErr = err
		}
	}
	return request, fmt.Errorf("无法从 origin 拉取 %s：%w", strings.Join(request.Refs, " / "), lastErr)
}
