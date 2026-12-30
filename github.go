package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

var githubIcon = lineIcon(`<path d="M9 19c-5 1.5-5-2.5-7-3m14 6v-3.87a3.37 3.37 0 0 0-.94-2.61c3.14-.35 6.44-1.54 6.44-7A5.44 5.44 0 0 0 20 4.77 5.07 5.07 0 0 0 19.91 1S18.73.65 16 2.48a13.38 13.38 0 0 0-7 0C6.27.65 5.09 1 5.09 1A5.07 5.07 0 0 0 5 4.77a5.44 5.44 0 0 0-1.5 3.78c0 5.42 3.3 6.61 6.44 7A3.37 3.37 0 0 0 9 18.13V22"/>`)

type ghUser struct {
	Login string `json:"login"`
}

type ghLabel struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

type ghComment struct {
	Author    ghUser `json:"author"`
	Body      string `json:"body"`
	CreatedAt string `json:"createdAt"`
}

type ghCheck struct {
	Name       string `json:"name"`
	Context    string `json:"context"`
	Status     string `json:"status"`
	State      string `json:"state"`
	Conclusion string `json:"conclusion"`
	DetailsURL string `json:"detailsUrl"`
	TargetURL  string `json:"targetUrl"`
}

func (ch ghCheck) title() string {
	if ch.Name != "" {
		return ch.Name
	}
	if ch.Context != "" {
		return ch.Context
	}
	return "Check"
}

func (ch ghCheck) url() string {
	if ch.DetailsURL != "" {
		return ch.DetailsURL
	}
	return ch.TargetURL
}

func (ch ghCheck) bucket() string {
	c := strings.ToUpper(ch.Conclusion)
	s := strings.ToUpper(ch.Status)
	st := strings.ToUpper(ch.State)
	switch {
	case c == "FAILURE" || c == "TIMED_OUT" || c == "CANCELLED" || c == "ACTION_REQUIRED" || st == "FAILURE" || st == "ERROR":
		return "fail"
	case c == "SUCCESS" || c == "NEUTRAL" || c == "SKIPPED" || st == "SUCCESS":
		return "pass"
	case s == "IN_PROGRESS" || s == "QUEUED" || s == "PENDING" || st == "PENDING":
		return "pending"
	default:
		return "pending"
	}
}

type ghPR struct {
	Number         int         `json:"number"`
	Title          string      `json:"title"`
	State          string      `json:"state"`
	IsDraft        bool        `json:"isDraft"`
	Author         ghUser      `json:"author"`
	HeadRefName    string      `json:"headRefName"`
	BaseRefName    string      `json:"baseRefName"`
	UpdatedAt      string      `json:"updatedAt"`
	URL            string      `json:"url"`
	Body           string      `json:"body"`
	ReviewDecision string      `json:"reviewDecision"`
	Labels         []ghLabel   `json:"labels"`
	Comments       []ghComment `json:"comments"`
	Checks         []ghCheck   `json:"statusCheckRollup"`
	Additions      int         `json:"additions"`
	Deletions      int         `json:"deletions"`
	ChangedFiles   int         `json:"changedFiles"`
}

type ghIssue struct {
	Number    int         `json:"number"`
	Title     string      `json:"title"`
	State     string      `json:"state"`
	Author    ghUser      `json:"author"`
	UpdatedAt string      `json:"updatedAt"`
	URL       string      `json:"url"`
	Body      string      `json:"body"`
	Labels    []ghLabel   `json:"labels"`
	Comments  []ghComment `json:"comments"`
}

type ghState struct {
	loaded        bool
	loading       bool
	err           string
	notInstalled  bool
	notLoggedIn   bool
	query         string
	section       string // "prs" or "issues"
	prs           []ghPR
	issues        []ghIssue
	newIssueOpen  bool
	newIssueTitle string
	newIssueBody  string
	newIssueBusy  bool
	cancel        context.CancelFunc
}

type githubTab struct {
	kind       string // "pr" or "issue"
	number     int
	title      string
	page       string // "conversation", "changes", "checks"
	loading    bool
	err        string
	pr         *ghPR
	issue      *ghIssue
	diffFiles  []commitDiffFile
	diffLoaded bool
	diffBusy   bool
	diffErr    string
	comment    string
	submitting bool
	scroll     ui.ScrollState
}

func ghShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func ghFormatTime(iso string) string {
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return iso
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%d 天前", int(d.Hours()/24))
	default:
		return t.Format("2006-01-02")
	}
}

func summarizeGHChecks(checks []ghCheck) (pass, fail, pending int) {
	for _, ch := range checks {
		switch ch.bucket() {
		case "fail":
			fail++
		case "pass":
			pass++
		default:
			pending++
		}
	}
	return pass, fail, pending
}

var ghSlugNonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

func issueWorktreeBranch(number int, title string) string {
	slug := strings.ToLower(strings.TrimSpace(title))
	slug = ghSlugNonAlnum.ReplaceAllString(slug, "-")
	slug = strings.Trim(slug, "-")
	if len(slug) > 36 {
		slug = strings.TrimRight(slug[:36], "-")
	}
	if slug == "" {
		return fmt.Sprintf("issue-%d", number)
	}
	return fmt.Sprintf("%d-%s", number, slug)
}

func formatIssuePrompt(issue ghIssue) string {
	var out strings.Builder
	fmt.Fprintf(&out, "请处理 GitHub Issue #%d: %s\n", issue.Number, issue.Title)
	if issue.URL != "" {
		fmt.Fprintf(&out, "链接: %s\n", issue.URL)
	}
	if strings.TrimSpace(issue.Body) != "" {
		out.WriteString("\n描述:\n")
		out.WriteString(strings.TrimSpace(issue.Body))
		out.WriteByte('\n')
	}
	if len(issue.Comments) > 0 {
		out.WriteString("\n讨论评论:\n")
		for _, cm := range issue.Comments {
			author := cm.Author.Login
			if author == "" {
				author = "unknown"
			}
			fmt.Fprintf(&out, "- @%s: %s\n", author, strings.TrimSpace(cm.Body))
		}
	}
	out.WriteString("\n请在当前工作区分析问题、实现修复并补充测试。")
	return out.String()
}

func classifyGHError(output string, err error) (notInstalled, notLoggedIn bool, msg string) {
	combined := strings.TrimSpace(output)
	if err != nil {
		if combined == "" {
			combined = err.Error()
		}
	}
	lower := strings.ToLower(combined)
	if strings.Contains(lower, "command not found") || strings.Contains(lower, "executable file not found") || strings.Contains(lower, "not recognized as an internal or external command") {
		return true, false, "未检测到 GitHub CLI (gh)，请先安装 gh。"
	}
	if strings.Contains(lower, "not logged into") || strings.Contains(lower, "gh auth login") || strings.Contains(lower, "authentication required") {
		return false, true, "尚未登录 GitHub CLI，请先执行 gh auth login。"
	}
	if strings.Contains(lower, "not a git repository") || strings.Contains(lower, "none of the git remotes") {
		return false, false, "当前仓库未配置 GitHub 远程地址。"
	}
	if combined == "" {
		combined = "读取 GitHub 数据失败。"
	}
	return false, false, combined
}

func (a *app) runGH(ctx context.Context, args ...string) (string, error) {
	if a.backend == nil || a.repo == nil {
		return "", fmt.Errorf("请先打开一个 Git 仓库")
	}
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, "gh")
	for _, arg := range args {
		parts = append(parts, ghShellQuote(arg))
	}
	cmd := strings.Join(parts, " ")
	res, err := a.backend.Run(ctx, a.repo.Root, cmd, 25*time.Second)
	if err != nil {
		return res.Output, err
	}
	if res.Code != 0 {
		out := strings.TrimSpace(res.Output)
		if out == "" {
			out = fmt.Sprintf("gh 退出码 %d", res.Code)
		}
		return res.Output, fmt.Errorf("%s", out)
	}
	return res.Output, nil
}

func (a *app) loadGitHub() {
	if a.repo == nil || a.disconnected || a.gh.loading {
		return
	}
	if a.gh.cancel != nil {
		a.gh.cancel()
	}
	ctx, cancel := context.WithCancel(a.projectCtx)
	a.gh.cancel = cancel
	a.gh.loading = true
	a.gh.err = ""
	a.gh.notInstalled = false
	a.gh.notLoggedIn = false
	gen := a.generation
	go func() {
		prOut, prErr := a.runGH(ctx, "pr", "list", "--state", "open", "--limit", "50",
			"--json", "number,title,state,isDraft,author,headRefName,baseRefName,updatedAt,labels,url,reviewDecision,statusCheckRollup")
		if prErr != nil {
			notInst, notLogin, msg := classifyGHError(prOut, prErr)
			a.update(func() {
				defer cancel()
				if gen != a.generation || ctx.Err() != nil {
					return
				}
				a.gh.loading, a.gh.loaded = false, true
				a.gh.notInstalled, a.gh.notLoggedIn, a.gh.err = notInst, notLogin, msg
			})
			return
		}
		var prs []ghPR
		_ = json.Unmarshal([]byte(prOut), &prs)

		issueOut, issueErr := a.runGH(ctx, "issue", "list", "--state", "open", "--limit", "50",
			"--json", "number,title,state,author,updatedAt,labels,url,comments")
		var issues []ghIssue
		if issueErr == nil {
			_ = json.Unmarshal([]byte(issueOut), &issues)
		}
		a.update(func() {
			defer cancel()
			if gen != a.generation || ctx.Err() != nil {
				return
			}
			a.gh.loading, a.gh.loaded = false, true
			a.gh.prs = prs
			a.gh.issues = issues
			if issueErr != nil {
				_, _, a.gh.err = classifyGHError(issueOut, issueErr)
			}
		})
	}()
}

func (a *app) githubBadge() string {
	if len(a.gh.prs) == 0 {
		return ""
	}
	return strconv.Itoa(len(a.gh.prs))
}

func (a *app) githubHeader(c *ui.Context, p palette) {
	ui.Row(c).FillWidth().Height(28).Shrink(0).AlignItems(ui.Center).Gap(2).Children(func() {
		ui.Text(c, "GitHub").FontSize(12).FontWeight(650).TextColor(p.text).Grow(1)
		if iconButton(c, plusIcon, "新建 Issue", false, p) {
			a.gh.newIssueOpen = true
			a.gh.newIssueTitle = ""
			a.gh.newIssueBody = ""
		}
		if iconButton(c, refreshIcon, "刷新 PR 与 Issue", a.gh.loading, p) {
			a.loadGitHub()
		}
		if iconButton(c, openFileIcon, "在浏览器打开 GitHub 仓库", false, p) {
			a.openGHRepoInBrowser()
		}
	})
}

func (a *app) openGHRepoInBrowser() {
	if a.repo == nil {
		return
	}
	ctx, cancel := context.WithTimeout(a.projectCtx, 10*time.Second)
	go func() {
		defer cancel()
		out, err := a.runGH(ctx, "repo", "view", "--json", "url", "-q", ".url")
		a.update(func() {
			if err != nil {
				a.report(err)
				return
			}
			if url := strings.TrimSpace(out); url != "" {
				a.openExternalURL(url)
			}
		})
	}()
}

func (a *app) openExternalURL(raw string) {
	if !ui.SafeToOpen(raw) {
		mygo.Clipboard.WriteText(raw)
		a.message, a.messageKind = "已复制链接："+raw, "info"
		return
	}
	if err := mygo.Shell.OpenExternal(raw); err != nil {
		a.report(err)
	}
}

func (a *app) githubView(c *ui.Context, p palette) {
	if a.repo == nil {
		ui.Text(c, "请先打开一个 Git 仓库以查看 GitHub PR 与 Issue。").FontSize(11.5).TextColor(p.muted).Padding(4)
		return
	}
	if !a.gh.loaded && !a.gh.loading {
		a.loadGitHub()
	}
	if a.gh.section == "" {
		a.gh.section = "prs"
	}
	ui.Column(c).Fill().MinHeight(0).Gap(6).Children(func() {
		// Section switcher
		ui.Row(c).FillWidth().Height(28).Shrink(0).Gap(4).Children(func() {
			prLabel := fmt.Sprintf("PR (%d)", len(a.gh.prs))
			issueLabel := fmt.Sprintf("Issue (%d)", len(a.gh.issues))
			if quiet(c, prLabel, a.gh.section == "prs", p) {
				a.gh.section = "prs"
			}
			if quiet(c, issueLabel, a.gh.section == "issues", p) {
				a.gh.section = "issues"
			}
		})
		a.panelFilter(c, p, "github", &a.gh.query, "筛选 GitHub", "按编号、标题或作者筛选…")
		if a.gh.loading && len(a.gh.prs) == 0 && len(a.gh.issues) == 0 {
			ui.Text(c, "正在通过 gh 读取仓库…").FontSize(11.5).TextColor(p.muted).Padding(4)
			return
		}
		if a.gh.err != "" {
			ui.Column(c).FillWidth().Padding(8).Gap(6).Background(p.card).Radius(6).Border(1, p.edge).Children(func() {
				ui.Text(c, a.gh.err).FontSize(11.5).TextColor(p.warn)
				ui.Row(c).Gap(6).Children(func() {
					if a.gh.notLoggedIn {
						if ui.PrimaryButton(c, "在终端登录 (gh auth login)").Height(26).Clicked() {
							a.startTerminal([]string{"gh", "auth", "login"}, "gh auth", nil)
						}
					}
					if ui.Button(c, "重试").Height(26).Clicked() {
						a.loadGitHub()
					}
				})
			})
			if len(a.gh.prs) == 0 && len(a.gh.issues) == 0 {
				return
			}
		}
		query := strings.ToLower(strings.TrimSpace(a.gh.query))
		ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Gap(3).Padding(0, 6, 0, 0).Children(func() {
				if a.gh.section == "prs" {
					shown := 0
					for _, pr := range a.gh.prs {
						if query != "" && !matchesGHQuery(query, pr.Number, pr.Title, pr.Author.Login, pr.HeadRefName, pr.Labels) {
							continue
						}
						shown++
						a.githubPRRow(c, p, pr)
					}
					if shown == 0 {
						ui.Text(c, "没有打开的 Pull Request。").FontSize(11.5).TextColor(p.muted).Padding(4)
					}
				} else {
					shown := 0
					for _, issue := range a.gh.issues {
						if query != "" && !matchesGHQuery(query, issue.Number, issue.Title, issue.Author.Login, "", issue.Labels) {
							continue
						}
						shown++
						a.githubIssueRow(c, p, issue)
					}
					if shown == 0 {
						ui.Text(c, "没有打开的 Issue。").FontSize(11.5).TextColor(p.muted).Padding(4)
					}
				}
			})
		})
	})
}

func matchesGHQuery(query string, number int, title, author, branch string, labels []ghLabel) bool {
	if strings.Contains(strconv.Itoa(number), strings.TrimPrefix(query, "#")) {
		return true
	}
	if strings.Contains(strings.ToLower(title), query) ||
		strings.Contains(strings.ToLower(author), query) ||
		strings.Contains(strings.ToLower(branch), query) {
		return true
	}
	for _, lb := range labels {
		if strings.Contains(strings.ToLower(lb.Name), query) {
			return true
		}
	}
	return false
}

func (a *app) githubPRRow(c *ui.Context, p palette, pr ghPR) {
	pass, fail, pending := summarizeGHChecks(pr.Checks)
	row := ui.ButtonBase(c.Key(fmt.Sprintf("pr-%d", pr.Number))).FillWidth().Padding(6, 8).Radius(5).
		AlignItems(ui.Start).Label(fmt.Sprintf("PR #%d %s", pr.Number, pr.Title))
	if row.Hovered() {
		row.Background(p.edge)
	}
	row.Children(func() {
		ui.Column(c).FillWidth().Gap(3).Children(func() {
			ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Children(func() {
				numColor := p.success
				if pr.IsDraft {
					numColor = p.muted
				}
				ui.Textf(c, "#%d", pr.Number).Font("monospace").FontSize(10.5).FontWeight(650).TextColor(numColor).Shrink(0)
				ui.Text(c, pr.Title).FontSize(11.5).TextColor(p.text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
			})
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				if pr.IsDraft {
					ui.Text(c, "草稿").FontSize(9.5).TextColor(p.muted)
				}
				if fail > 0 {
					ui.Textf(c, "✗ %d", fail).FontSize(9.5).TextColor(p.danger)
				} else if pending > 0 {
					ui.Textf(c, "⋯ %d", pending).FontSize(9.5).TextColor(p.warn)
				} else if pass > 0 {
					ui.Textf(c, "✓ %d", pass).FontSize(9.5).TextColor(p.success)
				}
				meta := pr.Author.Login
				if pr.UpdatedAt != "" {
					if meta != "" {
						meta += " · "
					}
					meta += ghFormatTime(pr.UpdatedAt)
				}
				ui.Text(c, meta).FontSize(10).TextColor(p.muted).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
			})
		})
	})
	row.Tooltip(fmt.Sprintf("#%d %s\n%s → %s", pr.Number, pr.Title, pr.HeadRefName, pr.BaseRefName))
	if row.Clicked() {
		a.openGitHubPR(pr.Number, pr.Title, "conversation")
	}
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item("打开 PR 详情").Chosen() {
			a.openGitHubPR(pr.Number, pr.Title, "conversation")
		}
		if m.Item("查看 PR 更改 (Diff)").Chosen() {
			a.openGitHubPR(pr.Number, pr.Title, "changes")
		}
		if m.Item("查看 CI Checks").Chosen() {
			a.openGitHubPR(pr.Number, pr.Title, "checks")
		}
		m.Separator()
		if m.Item("检出 PR 分支 (gh pr checkout)").Chosen() {
			a.checkoutGHPR(pr.Number)
		}
		if m.Item("在独立 Worktree 中打开 PR…").Chosen() {
			a.worktreePrompt = &worktreePrompt{
				Pull:         true,
				PullRequest:  strconv.Itoa(pr.Number),
				Location:     a.worktreeLocation,
				CopyIncludes: true,
				OpenAfter:    true,
			}
		}
		m.Separator()
		if pr.URL != "" && m.Item("在浏览器打开").Chosen() {
			a.openExternalURL(pr.URL)
		}
		if pr.URL != "" && m.Item("复制链接").Chosen() {
			mygo.Clipboard.WriteText(pr.URL)
		}
	})
}

func (a *app) githubIssueRow(c *ui.Context, p palette, issue ghIssue) {
	row := ui.ButtonBase(c.Key(fmt.Sprintf("issue-%d", issue.Number))).FillWidth().Padding(6, 8).Radius(5).
		AlignItems(ui.Start).Label(fmt.Sprintf("Issue #%d %s", issue.Number, issue.Title))
	if row.Hovered() {
		row.Background(p.edge)
	}
	row.Children(func() {
		ui.Column(c).FillWidth().Gap(3).Children(func() {
			ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Children(func() {
				ui.Textf(c, "#%d", issue.Number).Font("monospace").FontSize(10.5).FontWeight(650).TextColor(p.accent).Shrink(0)
				ui.Text(c, issue.Title).FontSize(11.5).TextColor(p.text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
			})
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				meta := issue.Author.Login
				if len(issue.Comments) > 0 {
					meta += fmt.Sprintf(" · %d 评论", len(issue.Comments))
				}
				if issue.UpdatedAt != "" {
					if meta != "" {
						meta += " · "
					}
					meta += ghFormatTime(issue.UpdatedAt)
				}
				ui.Text(c, meta).FontSize(10).TextColor(p.muted).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
			})
		})
	})
	row.Tooltip(fmt.Sprintf("Issue #%d %s", issue.Number, issue.Title))
	if row.Clicked() {
		a.openGitHubIssue(issue.Number, issue.Title)
	}
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item("打开 Issue 详情").Chosen() {
			a.openGitHubIssue(issue.Number, issue.Title)
		}
		if m.Item("Work on Issue（建 Worktree 并交付 Agent）").Chosen() {
			a.workOnGitHubIssue(issue)
		}
		if m.Item("发送 Issue 到 Agent 对话").Chosen() {
			a.sendIssueToAgent(issue)
		}
		m.Separator()
		if issue.URL != "" && m.Item("在浏览器打开").Chosen() {
			a.openExternalURL(issue.URL)
		}
		if issue.URL != "" && m.Item("复制链接").Chosen() {
			mygo.Clipboard.WriteText(issue.URL)
		}
	})
}

func (a *app) openGitHubPR(number int, title, page string) {
	if page == "" {
		page = "conversation"
	}
	key := fmt.Sprintf("PR #%d", number)
	for i, tab := range a.tabs {
		if tab.ghItem != nil && tab.ghItem.kind == "pr" && tab.ghItem.number == number {
			tab.ghItem.page = page
			a.focusTab(i)
			if page == "changes" && !tab.ghItem.diffLoaded && !tab.ghItem.diffBusy {
				a.loadGitHubPRDiff(tab.ghItem)
			}
			return
		}
	}
	gt := &githubTab{kind: "pr", number: number, title: title, page: page, loading: true}
	tab := &fileTab{path: key, ghItem: gt}
	a.tabs = append(a.tabs, tab)
	a.focusTab(len(a.tabs) - 1)
	a.refreshGitHubTab(gt)
	if page == "changes" {
		a.loadGitHubPRDiff(gt)
	}
}

func (a *app) openGitHubIssue(number int, title string) {
	key := fmt.Sprintf("Issue #%d", number)
	for i, tab := range a.tabs {
		if tab.ghItem != nil && tab.ghItem.kind == "issue" && tab.ghItem.number == number {
			a.focusTab(i)
			return
		}
	}
	gt := &githubTab{kind: "issue", number: number, title: title, page: "conversation", loading: true}
	tab := &fileTab{path: key, ghItem: gt}
	a.tabs = append(a.tabs, tab)
	a.focusTab(len(a.tabs) - 1)
	a.refreshGitHubTab(gt)
}

func (a *app) refreshGitHubTab(gt *githubTab) {
	if gt == nil || a.repo == nil {
		return
	}
	gt.loading = true
	gt.err = ""
	gen := a.generation
	ctx := a.projectCtx
	go func() {
		if gt.kind == "pr" {
			out, err := a.runGH(ctx, "pr", "view", strconv.Itoa(gt.number),
				"--json", "number,title,state,isDraft,author,headRefName,baseRefName,updatedAt,url,body,reviewDecision,labels,comments,statusCheckRollup,additions,deletions,changedFiles")
			a.update(func() {
				if gen != a.generation {
					return
				}
				gt.loading = false
				if err != nil {
					_, _, gt.err = classifyGHError(out, err)
					return
				}
				var pr ghPR
				if err := json.Unmarshal([]byte(out), &pr); err != nil {
					gt.err = "解析 PR 详情失败：" + err.Error()
					return
				}
				gt.pr = &pr
				gt.title = pr.Title
			})
			return
		}
		out, err := a.runGH(ctx, "issue", "view", strconv.Itoa(gt.number),
			"--json", "number,title,state,author,updatedAt,url,body,labels,comments")
		a.update(func() {
			if gen != a.generation {
				return
			}
			gt.loading = false
			if err != nil {
				_, _, gt.err = classifyGHError(out, err)
				return
			}
			var issue ghIssue
			if err := json.Unmarshal([]byte(out), &issue); err != nil {
				gt.err = "解析 Issue 详情失败：" + err.Error()
				return
			}
			gt.issue = &issue
			gt.title = issue.Title
		})
	}()
}

func (a *app) loadGitHubPRDiff(gt *githubTab) {
	if gt == nil || gt.kind != "pr" || gt.diffBusy || a.repo == nil {
		return
	}
	gt.diffBusy = true
	gt.diffErr = ""
	gen := a.generation
	ctx := a.projectCtx
	go func() {
		out, err := a.runGH(ctx, "pr", "diff", strconv.Itoa(gt.number))
		a.update(func() {
			if gen != a.generation {
				return
			}
			gt.diffBusy = false
			gt.diffLoaded = true
			if err != nil {
				_, _, gt.diffErr = classifyGHError(out, err)
				return
			}
			patches, parseErr := editor.ParsePatch(out)
			if parseErr != nil {
				gt.diffErr = "解析 PR Diff 失败：" + parseErr.Error()
				return
			}
			var files []commitDiffFile
			for _, fp := range patches {
				name := fp.NewName
				if name == "" || name == "/dev/null" {
					name = fp.OldName
				}
				code := "M"
				if fp.OldName == "" || fp.OldName == "/dev/null" {
					code = "A"
				} else if fp.NewName == "" || fp.NewName == "/dev/null" {
					code = "D"
				} else if fp.OldName != fp.NewName {
					code = "R"
				}
				item := commitDiffFile{code: code, path: name, original: fp.OldName}
				if fp.Binary {
					item.note = "二进制文件"
				} else {
					diff := &editor.DiffState{FitContent: true}
					diff.SetPatch(fp)
					lang := a.languageForFile(name)
					diff.Old.SetLanguage(lang)
					diff.New.SetLanguage(lang)
					item.diff = diff
				}
				files = append(files, item)
			}
			gt.diffFiles = files
		})
	}()
}

func (a *app) checkoutGHPR(number int) {
	if a.repo == nil {
		return
	}
	a.runGitAction(func() error {
		_, err := a.runGH(a.projectCtx, "pr", "checkout", strconv.Itoa(number))
		return err
	}, func() {
		a.invalidateGitHistory()
		a.message, a.messageKind = fmt.Sprintf("已检出 PR #%d。", number), "success"
	})
}

func (a *app) submitGHComment(gt *githubTab) {
	if gt == nil || gt.submitting {
		return
	}
	body := strings.TrimSpace(gt.comment)
	if body == "" {
		return
	}
	gt.submitting = true
	gen := a.generation
	ctx := a.projectCtx
	kind, num := gt.kind, gt.number
	go func() {
		_, err := a.runGH(ctx, kind, "comment", strconv.Itoa(num), "--body", body)
		a.update(func() {
			if gen != a.generation {
				return
			}
			gt.submitting = false
			if err != nil {
				a.report(err)
				return
			}
			gt.comment = ""
			a.message, a.messageKind = "评论已发布。", "success"
			a.refreshGitHubTab(gt)
		})
	}()
}

func (a *app) mergeGHPR(gt *githubTab, method string) {
	if gt == nil || gt.kind != "pr" || gt.submitting {
		return
	}
	flag := "--merge"
	if method == "squash" {
		flag = "--squash"
	} else if method == "rebase" {
		flag = "--rebase"
	}
	gt.submitting = true
	gen := a.generation
	ctx := a.projectCtx
	num := gt.number
	go func() {
		_, err := a.runGH(ctx, "pr", "merge", strconv.Itoa(num), flag)
		a.update(func() {
			if gen != a.generation {
				return
			}
			gt.submitting = false
			if err != nil {
				a.report(err)
				return
			}
			a.message, a.messageKind = fmt.Sprintf("已合并 PR #%d。", num), "success"
			a.refreshGitHubTab(gt)
			a.loadGitHub()
		})
	}()
}

func (a *app) approveGHPR(gt *githubTab) {
	if gt == nil || gt.kind != "pr" || gt.submitting {
		return
	}
	gt.submitting = true
	gen := a.generation
	ctx := a.projectCtx
	num := gt.number
	go func() {
		_, err := a.runGH(ctx, "pr", "review", strconv.Itoa(num), "--approve")
		a.update(func() {
			if gen != a.generation {
				return
			}
			gt.submitting = false
			if err != nil {
				a.report(err)
				return
			}
			a.message, a.messageKind = fmt.Sprintf("已批准 PR #%d。", num), "success"
			a.refreshGitHubTab(gt)
		})
	}()
}

func (a *app) toggleGHIssueState(gt *githubTab, reopen bool) {
	if gt == nil || gt.kind != "issue" || gt.submitting {
		return
	}
	verb := "close"
	doneMsg := fmt.Sprintf("已关闭 Issue #%d。", gt.number)
	if reopen {
		verb = "reopen"
		doneMsg = fmt.Sprintf("已重新打开 Issue #%d。", gt.number)
	}
	gt.submitting = true
	gen := a.generation
	ctx := a.projectCtx
	num := gt.number
	go func() {
		_, err := a.runGH(ctx, "issue", verb, strconv.Itoa(num))
		a.update(func() {
			if gen != a.generation {
				return
			}
			gt.submitting = false
			if err != nil {
				a.report(err)
				return
			}
			a.message, a.messageKind = doneMsg, "success"
			a.refreshGitHubTab(gt)
			a.loadGitHub()
		})
	}()
}

func (a *app) createGHIssue() {
	if a.gh.newIssueBusy {
		return
	}
	title := strings.TrimSpace(a.gh.newIssueTitle)
	if title == "" {
		a.message, a.messageKind = "请输入 Issue 标题。", "info"
		return
	}
	body := a.gh.newIssueBody
	a.gh.newIssueBusy = true
	gen := a.generation
	ctx := a.projectCtx
	go func() {
		out, err := a.runGH(ctx, "issue", "create", "--title", title, "--body", body)
		a.update(func() {
			if gen != a.generation {
				return
			}
			a.gh.newIssueBusy = false
			if err != nil {
				a.report(err)
				return
			}
			a.gh.newIssueOpen = false
			a.gh.newIssueTitle = ""
			a.gh.newIssueBody = ""
			a.message, a.messageKind = "Issue 已创建："+strings.TrimSpace(out), "success"
			a.loadGitHub()
		})
	}()
}

func (a *app) sendIssueToAgent(issue ghIssue) {
	prompt := formatIssuePrompt(issue)
	a.chat.state.input = prompt
	a.chat.state.caretPending = len(prompt)
	a.showRightPanel("agent")
	if tab := a.chatActive(); tab != nil {
		a.openChatTab(tab)
	}
	a.message, a.messageKind = fmt.Sprintf("已将 Issue #%d 填入 Agent 对话框。", issue.Number), "success"
}

// workOnGitHubIssue creates (or reuses) a dedicated git worktree for the issue
// and loads the issue context into the Agent composer ready for execution.
func (a *app) workOnGitHubIssue(issue ghIssue) {
	if a.repo == nil {
		return
	}
	branch := issueWorktreeBranch(issue.Number, issue.Title)
	if wt, ok := a.worktreeOfBranch(branch); ok {
		a.sendIssueToAgent(issue)
		a.switchWorktree(wt)
		return
	}
	parent := filepath.Dir(a.repo.Root)
	wtDir := filepath.Join(parent, filepath.Base(a.repo.Root)+".worktrees", branch)
	if a.worktreeLocation != "" {
		wtDir = filepath.Join(a.worktreeLocation, branch)
	}
	backend, ctx, root, gen := a.backend, a.projectCtx, a.repo.Root, a.generation
	prompt := formatIssuePrompt(issue)
	a.message, a.messageKind = fmt.Sprintf("正在为 Issue #%d 创建 Worktree (%s)…", issue.Number, branch), "info"
	go func() {
		_, err := backend.Git(ctx, root, "worktree", "add", "-b", branch, wtDir)
		if err != nil {
			// Branch may already exist without a worktree; retry attaching it.
			_, err = backend.Git(ctx, root, "worktree", "add", wtDir, branch)
		}
		a.update(func() {
			if gen != a.generation {
				return
			}
			if err != nil {
				a.report(err)
				return
			}
			a.loadWorktrees()
			a.chat.state.input = prompt
			a.chat.state.caretPending = len(prompt)
			a.showRightPanel("agent")
			a.message, a.messageKind = fmt.Sprintf("已创建 Worktree %s，并将 Issue #%d 填入 Agent 对话框。", branch, issue.Number), "success"
		})
	}()
}

func (a *app) githubTabView(c *ui.Context, p palette, gt *githubTab, pane int) {
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		// Top header bar
		ui.Row(c).FillWidth().Height(36).Shrink(0).Padding(0, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, githubIcon).Size(14, 14).TextColor(p.accent)
			stateText := ""
			stateColor := p.success
			if gt.pr != nil {
				stateText = gt.pr.State
				if gt.pr.IsDraft {
					stateText = "DRAFT"
					stateColor = p.muted
				} else if gt.pr.State == "MERGED" {
					stateColor = p.accent
				} else if gt.pr.State == "CLOSED" {
					stateColor = p.danger
				}
			} else if gt.issue != nil {
				stateText = gt.issue.State
				if gt.issue.State == "CLOSED" {
					stateColor = p.danger
				}
			}
			if stateText != "" {
				ui.Text(c, stateText).FontSize(10).FontWeight(700).TextColor(stateColor).Shrink(0)
			}
			ui.Textf(c, "#%d", gt.number).Font("monospace").FontSize(11.5).TextColor(p.muted).Shrink(0)
			ui.Text(c, gt.title).FontSize(12.5).FontWeight(650).TextColor(p.text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(gt.title)
			if gt.kind == "pr" && gt.pr != nil {
				if quiet(c, "检出", false, p) {
					a.checkoutGHPR(gt.number)
				}
				if gt.pr.State == "OPEN" {
					if quiet(c, "批准", false, p) {
						a.approveGHPR(gt)
					}
					mergeBtn := quietRow(c, "合并 ▾", false, p)
					mergeBtn.Menu(func(m *ui.Menu) {
						if m.Item("Merge Commit").Chosen() {
							a.mergeGHPR(gt, "merge")
						}
						if m.Item("Squash and Merge").Chosen() {
							a.mergeGHPR(gt, "squash")
						}
						if m.Item("Rebase and Merge").Chosen() {
							a.mergeGHPR(gt, "rebase")
						}
					})
				}
			}
			if gt.kind == "issue" && gt.issue != nil {
				if quiet(c, "Work on Issue", false, p) {
					a.workOnGitHubIssue(*gt.issue)
				}
				if quiet(c, "发给 Agent", false, p) {
					a.sendIssueToAgent(*gt.issue)
				}
				if gt.issue.State == "OPEN" {
					if quiet(c, "关闭", false, p) {
						a.toggleGHIssueState(gt, false)
					}
				} else {
					if quiet(c, "重新打开", false, p) {
						a.toggleGHIssueState(gt, true)
					}
				}
			}
			if smallIconButton(c, refreshIcon, "刷新", p) {
				a.refreshGitHubTab(gt)
				if gt.kind == "pr" && gt.page == "changes" {
					gt.diffLoaded = false
					a.loadGitHubPRDiff(gt)
				}
			}
			itemURL := ""
			if gt.pr != nil {
				itemURL = gt.pr.URL
			} else if gt.issue != nil {
				itemURL = gt.issue.URL
			}
			if itemURL != "" {
				if smallIconButton(c, openFileIcon, "在浏览器打开", p) {
					a.openExternalURL(itemURL)
				}
			}
		})
		// Sub-tabs for PR
		if gt.kind == "pr" {
			ui.Row(c).FillWidth().Height(30).Shrink(0).Padding(0, 12).Gap(6).AlignItems(ui.Center).
				Background(p.wash).Children(func() {
				if quiet(c, "对话", gt.page == "conversation", p) {
					gt.page = "conversation"
				}
				changesTitle := "更改"
				if gt.pr != nil && gt.pr.ChangedFiles > 0 {
					changesTitle = fmt.Sprintf("更改 (%d)", gt.pr.ChangedFiles)
				}
				if quiet(c, changesTitle, gt.page == "changes", p) {
					gt.page = "changes"
					if !gt.diffLoaded && !gt.diffBusy {
						a.loadGitHubPRDiff(gt)
					}
				}
				checksTitle := "Checks"
				if gt.pr != nil && len(gt.pr.Checks) > 0 {
					checksTitle = fmt.Sprintf("Checks (%d)", len(gt.pr.Checks))
				}
				if quiet(c, checksTitle, gt.page == "checks", p) {
					gt.page = "checks"
				}
				ui.Spacer(c)
				if gt.page == "changes" {
					a.diffReviewToolbarControls(c, p)
					a.diffLayoutControls(c, p)
				} else if gt.pr != nil && gt.pr.HeadRefName != "" {
					ui.Text(c, gt.pr.HeadRefName+" → "+gt.pr.BaseRefName).Font("monospace").FontSize(10.5).TextColor(p.muted)
				}
			})
		}
		ui.Divider(c)
		if gt.loading && gt.pr == nil && gt.issue == nil {
			ui.Text(c, "正在读取详情…").FontSize(12).TextColor(p.muted).Padding(16)
			return
		}
		if gt.err != "" {
			ui.Text(c, gt.err).FontSize(12).TextColor(p.danger).Padding(16)
			return
		}
		switch gt.page {
		case "changes":
			a.githubPRChangesView(c, p, gt, pane)
		case "checks":
			a.githubPRChecksView(c, p, gt)
		default:
			a.githubConversationView(c, p, gt)
		}
	})
}

func (a *app) githubConversationView(c *ui.Context, p palette, gt *githubTab) {
	var author, updated, body string
	var labels []ghLabel
	var comments []ghComment
	if gt.pr != nil {
		author, updated, body = gt.pr.Author.Login, gt.pr.UpdatedAt, gt.pr.Body
		labels, comments = gt.pr.Labels, gt.pr.Comments
	} else if gt.issue != nil {
		author, updated, body = gt.issue.Author.Login, gt.issue.UpdatedAt, gt.issue.Body
		labels, comments = gt.issue.Labels, gt.issue.Comments
	}
	ui.Scroll(c).Key(fmt.Sprintf("gh-conv-%s-%d", gt.kind, gt.number)).FillWidth().Grow(1).MinHeight(0).TrackScroll(&gt.scroll).Children(func() {
		ui.Column(c).FillWidth().Padding(16, 20).Gap(14).Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
				if author != "" {
					ui.Text(c, "@"+author).FontSize(11.5).FontWeight(650).TextColor(p.text)
				}
				if updated != "" {
					ui.Text(c, "更新于 "+ghFormatTime(updated)).FontSize(11).TextColor(p.muted)
				}
				for _, lb := range labels {
					ui.Row(c).Padding(2, 6).Radius(4).Background(p.selected).Children(func() {
						ui.Text(c, lb.Name).FontSize(10).TextColor(p.text)
					})
				}
			})
			ui.Column(c).FillWidth().Padding(12).Radius(6).Background(p.wash).Border(1, p.edge).Children(func() {
				if strings.TrimSpace(body) == "" {
					ui.Text(c, "（无描述）").FontSize(12).TextColor(p.muted)
				} else {
					markdown.View(c, body, nil).FillWidth()
				}
			})
			if len(comments) > 0 {
				ui.Textf(c, "评论 (%d)", len(comments)).FontSize(12).FontWeight(650).TextColor(p.text)
				for idx, cm := range comments {
					ui.Column(c).Key(idx).FillWidth().Padding(10, 12).Gap(6).Radius(6).Background(p.wash).Border(1, p.edge).Children(func() {
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, "@"+cm.Author.Login).FontSize(11).FontWeight(650).TextColor(p.accent)
							ui.Text(c, ghFormatTime(cm.CreatedAt)).FontSize(10).TextColor(p.muted)
						})
						markdown.View(c, cm.Body, nil).FillWidth()
					})
				}
			}
			// Comment composer
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				ui.Text(c, "发表评论").FontSize(12).FontWeight(650).TextColor(p.text)
				input := ui.TextInput(c, &gt.comment).FillWidth().Height(64).Padding(6, 8).
					Placeholder("输入评论内容（Markdown）…").Label("GitHub 评论")
				submitted := input.Submitted()
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					ui.Spacer(c)
					if ui.PrimaryButton(c, "发布评论").Disabled(gt.submitting || strings.TrimSpace(gt.comment) == "").Clicked() || (submitted && !gt.submitting) {
						a.submitGHComment(gt)
					}
				})
			})
		})
	})
}

func (a *app) githubPRChangesView(c *ui.Context, p palette, gt *githubTab, pane int) {
	if gt.diffBusy {
		ui.Text(c, "正在读取 PR 差异…").FontSize(12).TextColor(p.muted).Padding(16)
		return
	}
	if gt.diffErr != "" {
		ui.Text(c, gt.diffErr).FontSize(12).TextColor(p.danger).Padding(16)
		return
	}
	if len(gt.diffFiles) == 0 {
		ui.Text(c, "没有文件变更。").FontSize(12).TextColor(p.muted).Padding(16)
		return
	}
	ui.Scroll(c).Key(fmt.Sprintf("gh-diff-%d", gt.number)).FillWidth().Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Children(func() {
			for i := range gt.diffFiles {
				f := &gt.diffFiles[i]
				ui.Column(c).Key(f.path).FillWidth().Shrink(0).Children(func() {
					ui.Row(c).FillWidth().Height(30).Shrink(0).Padding(0, 10).Gap(7).Background(p.wash).AlignItems(ui.Center).Children(func() {
						b := ui.ButtonBase(c).Grow(1).MinWidth(0).Height(30).Gap(7).AlignItems(ui.Center).Label("折叠 " + f.path)
						b.Children(func() {
							icon := chevronDownIcon
							if f.folded {
								icon = chevronRightIcon
							}
							ui.Icon(c, icon).Size(10, 10).TextColor(p.muted)
							ui.Text(c, f.code[:1]).FontSize(11).FontWeight(650).TextColor(logCodeColor(f.code, p))
							ui.Text(c, f.path).FontSize(11.5).TextColor(p.text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
						})
						if b.Clicked() {
							a.focusPaneOn(pane)
							f.folded = !f.folded
						}
					})
					if !f.folded {
						if f.diff != nil {
							f.diff.Layout = a.diffLayout
							f.diff.ExpandUnchanged = a.diffExpandUnchanged
							f.diff.Font, f.diff.LineHeight, f.diff.TabSize = a.editorFont(), a.editorLineHeight(), a.tabSize
							a.syncDiffAnnotations(f.path, f.diff)
							editor.DiffView(c, f.diff).FillWidth().Shrink(0)
						} else if f.note != "" {
							ui.Text(c, f.note).FontSize(11).TextColor(p.muted).Padding(10)
						}
					}
					ui.Divider(c)
				})
			}
		})
	})
}

func (a *app) githubPRChecksView(c *ui.Context, p palette, gt *githubTab) {
	if gt.pr == nil || len(gt.pr.Checks) == 0 {
		ui.Text(c, "当前 PR 没有 CI Checks 记录。").FontSize(12).TextColor(p.muted).Padding(16)
		return
	}
	ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Padding(12, 16).Gap(6).Children(func() {
			for i, ch := range gt.pr.Checks {
				ch := ch
				badge, color := "⋯ 运行中", p.warn
				switch ch.bucket() {
				case "pass":
					badge, color = "✓ 通过", p.success
				case "fail":
					badge, color = "✗ 失败", p.danger
				}
				ui.Row(c).Key(i).FillWidth().Padding(8, 10).Gap(8).Radius(5).Background(p.wash).Border(1, p.edge).AlignItems(ui.Center).Children(func() {
					ui.Text(c, badge).FontSize(11).FontWeight(650).TextColor(color).Width(64).Shrink(0)
					ui.Text(c, ch.title()).FontSize(12).TextColor(p.text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
					if u := ch.url(); u != "" {
						if quiet(c, "查看详情", false, p) {
							a.openExternalURL(u)
						}
					}
				})
			}
		})
	})
}

func (a *app) githubNewIssueDialog(c *ui.Context, p palette) {
	if !a.gh.newIssueOpen {
		return
	}
	ui.Modal(c, &a.gh.newIssueOpen, func() {
		ui.Column(c).Width(480).Padding(20).Gap(12).Children(func() {
			ui.Text(c, "新建 GitHub Issue").FontSize(16).FontWeight(650)
			ui.TextInput(c, &a.gh.newIssueTitle).FillWidth().Placeholder("标题…").AutoFocus()
			ui.TextInput(c, &a.gh.newIssueBody).FillWidth().Height(110).Placeholder("描述（支持 Markdown）…")
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, "取消").Clicked() {
					a.gh.newIssueOpen = false
				}
				if ui.PrimaryButton(c, "创建 Issue").Disabled(a.gh.newIssueBusy || strings.TrimSpace(a.gh.newIssueTitle) == "").Clicked() {
					a.createGHIssue()
				}
			})
		})
	})
}
