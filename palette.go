package main

import (
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// command is one thing the command palette can do.
type command struct {
	title string
	hint  string
	run   func()
}

func commandParts(title string) (string, string) {
	if category, name, ok := strings.Cut(title, "："); ok {
		return category, name
	}
	return "命令", title
}

// useCommand counts a command's uses, so that the palette offers what the
// user runs first.
func (a *app) useCommand(title string) {
	a.commandUses[title]++
}

// commands are what the palette offers, in the order it shows them.
func (a *app) commands() []command {
	list := []command{
		{title: "文件：快速打开…", hint: "按文件名或路径查找", run: func() { a.quickQuery = ""; a.quickOpen = true }},
		{title: "文件：最近的文件…", hint: "重新打开最近编辑的文件", run: func() { a.recentQuery = ""; a.recentOpen = true }},
		{title: "文件：打开文件夹…", hint: "选择本地项目", run: a.chooseProject},
		{title: "文件：在新窗口打开文件夹…", hint: "另一个窗口打开另一个项目", run: a.chooseProjectInNewWindow},
		{title: "文件：新建窗口", hint: "CmdOrCtrl+Shift+N，当前项目开在另一个窗口", run: a.newWindow},
		{title: "文件：新建项目…", hint: "创建一个文件夹并打开", run: a.openProjectPrompt},
		{title: "文件：克隆仓库…", hint: "从 Git 地址克隆并打开", run: a.openClonePrompt},
		{title: "文件：新建未命名标签页", hint: "CmdOrCtrl+N，打开临时草稿，粘贴自动识别语法", run: a.newUntitledTab},
		{title: "文件：新建文件…", hint: "在项目根目录创建", run: func() { a.prompt = &namePrompt{} }},
		{title: "文件：保存", hint: "保存当前文件", run: a.save},
		{title: "文件：另存为…", hint: "CmdOrCtrl+Shift+S，将当前文件或草稿保存到指定路径", run: func() { a.openSaveAs(a.active()) }},
		{title: "文件：保存全部", hint: "CmdOrCtrl+Alt+S，保存所有已修改的打开文件", run: a.saveAll},
		{title: "文件：重新打开关闭的标签页", hint: "CmdOrCtrl+Shift+T，恢复最近关闭的文件与光标位置", run: a.reopenClosedTab},
		{title: "文件：关闭标签页", hint: "关闭当前文件", run: func() { a.closeTab(a.activeIndex()) }},
		{title: "文件：关闭右侧标签页", hint: "只留下当前标签页和它左边的", run: func() { a.closeTabsToRight(a.activeIndex()) }},
		{title: "文件：关闭已保存的标签页", hint: "留下有未保存修改的", run: a.closeSavedTabs},
		{title: "导航：后退", hint: "回到上一个位置（macOS 为 Ctrl+-，其他系统为 Alt+←）", run: a.goBack},
		{title: "导航：前进", hint: "回到后退前的位置（macOS 为 Ctrl+Shift+-，其他系统为 Alt+→）", run: a.goForward},
		{title: "视图：切换源码／预览", hint: "CmdOrCtrl+Shift+V，支持 Markdown、SVG 与 HTML", run: a.toggleMarkdownAnywhere},
		{title: "视图：并排显示源码与预览", hint: "在当前编辑器标签内并排显示 Markdown、SVG 或 HTML", run: a.showDocumentPreviewBeside},
		{title: "视图：显示字节", hint: "以十六进制查看当前文件的磁盘内容", run: a.toggleBytesView},
		{title: "导航：下一个相关文件", hint: "在同一目录的 server.go 与 server_test.go 等之间移动", run: func() { a.nextCounterpart(1) }},
		{title: "导航：上一个相关文件", hint: "同一目录里的相关文件，反向移动", run: func() { a.nextCounterpart(-1) }},
		{title: "导航：下一个函数／方法", hint: "移到下一个函数、方法、类或 Markdown 标题", run: func() { a.nextDeclaration(1) }},
		{title: "导航：上一个函数／方法", hint: "移到上一个函数、方法、类或 Markdown 标题", run: func() { a.nextDeclaration(-1) }},
		{title: "导航：下一个问题", hint: "F8，在本文件中循环", run: func() { a.nextProblem(1) }},
		{title: "导航：上一个问题", hint: "Shift+F8，在本文件中循环", run: func() { a.nextProblem(-1) }},
		{title: "代码：转到文件中的符号…", hint: "CmdOrCtrl+R，或快速打开里打 @", run: func() { a.quickQuery = "@"; a.quickOpen = true }},
		{title: "代码：转到工作区符号…", hint: "CmdOrCtrl+Shift+R", run: a.workspaceSymbolsCommand},
		{title: "代码：快速修复…", hint: "CmdOrCtrl+.", run: a.quickFixes},
		{title: "代码：转到类型定义", hint: "通过语言服务器跳到符号的类型定义", run: a.gotoTypeDefinition},
		{title: "代码：查找实现…", hint: "CmdOrCtrl+F12，通过语言服务器查找接口或类型的实现", run: a.gotoImplementation},
		{title: "代码：查找引用…", hint: "Shift+F12", run: a.findReferences},
		{title: "代码：复制所选行的链接", hint: "GitHub、GitLab 等仓库里的地址", run: a.copyLink},
		{title: "代码：重命名符号…", hint: "F2，经语言服务器", run: a.renameSymbol},
		{title: "文件：重命名当前文件…", hint: "", run: a.renameActiveFile},
		{title: "搜索：全部替换…", hint: "把项目中的查询全部替换", run: func() {
			a.showLeftPanel("search")
			if strings.TrimSpace(a.searchQuery) != "" {
				a.panelFocus = "replace"
			}
		}},
		{title: "工作环境：连接…", hint: "SSH、WSL 或 Docker", run: a.showConnectionPrompt},
		{title: "工作环境：管理与最近项目", hint: "保存的连接配置", run: func() { a.settingsOpen = true; a.settingsSection = settingsEnv }},
		{title: "工作环境：重新连接当前环境", hint: "重建核心通道", run: a.reconnect},
		{title: "搜索：项目全文搜索", hint: "在项目文件中查找文本", run: func() { a.showLeftPanel("search") }},
		{title: "搜索：项目符号", hint: "查找函数、类型和类", run: a.symbolsCommand},
		{title: "视图：大纲", hint: "当前文件的结构", run: func() { a.showRightPanel("outline") }},
		{title: "代码：格式化文件", hint: "用语言服务器格式化当前文件", run: a.lspFormat},
		{title: "代码：整理导入", hint: "通过语言服务器整理 import", run: a.organizeImportsCommand},
		{title: "代码：自动修复全部", hint: "通过语言服务器应用 source.fixAll", run: a.fixAllCommand},
		{title: "代码：更改语言模式…", hint: "切换当前标签页的语法高亮与语言服务器", run: a.openLanguagePicker},
		{title: "编辑：向上添加光标", hint: "CmdOrCtrl+Alt+Up，多光标编辑", run: func() { a.runEditorCommand(editor.AddCursorAbove) }},
		{title: "编辑：向下添加光标", hint: "CmdOrCtrl+Alt+Down，多光标编辑", run: func() { a.runEditorCommand(editor.AddCursorBelow) }},
		{title: "编辑：选择下一个匹配项", hint: "将下一个相同词加入多光标选区", run: func() { a.runEditorCommand(editor.SelectNext) }},
		{title: "编辑：选择全部匹配项", hint: "选中当前词或选区的全部匹配", run: func() { a.runEditorCommand(editor.SelectAllMatches) }},
		{title: "编辑：将选区拆分为多行光标", hint: "在选区每一行末尾放置光标", run: func() { a.runEditorCommand(editor.SplitSelectionIntoLines) }},
		{title: "编辑：折叠当前代码块", hint: "CmdOrCtrl+Alt+[", run: func() { a.runEditorCommand(editor.Fold) }},
		{title: "编辑：展开当前代码块", hint: "CmdOrCtrl+Alt+]", run: func() { a.runEditorCommand(editor.Unfold) }},
		{title: "编辑：折叠全部代码块", hint: "折叠当前文件所有可折叠区域", run: func() { a.runEditorCommand(editor.FoldAll) }},
		{title: "编辑：展开全部代码块", hint: "展开当前文件所有折叠区域", run: func() { a.runEditorCommand(editor.UnfoldAll) }},
		{title: "编辑：排序选中行", hint: "按字典序升序排列选中行", run: func() { a.runEditorCommand(editor.SortLines) }},
		{title: "编辑：去除重复行", hint: "移除选区或文件中的相邻重复行", run: func() { a.runEditorCommand(editor.UniqueLines) }},
		{title: "编辑：去除行尾空白", hint: "立即清理当前文件所有行尾空格与制表符", run: func() { a.runEditorCommand(editor.TrimTrailingWhitespace) }},
		{title: "编辑：转换为全部大写 (UPPERCASE)", hint: "将选中文本转为大写", run: func() { a.runEditorCommand(editor.Uppercase) }},
		{title: "编辑：转换为全部小写 (lowercase)", hint: "将选中文本转为小写", run: func() { a.runEditorCommand(editor.Lowercase) }},
		{title: "编辑：转换为词首大写 (Title Case)", hint: "将选中单词首字母大写", run: func() { a.runEditorCommand(editor.TitleCase) }},
		{title: "编辑：转换为小驼峰 (camelCase)", hint: "命名风格转换", run: func() { a.runEditorCommand(editor.CamelCase) }},
		{title: "编辑：转换为大驼峰 (PascalCase)", hint: "命名风格转换", run: func() { a.runEditorCommand(editor.PascalCase) }},
		{title: "编辑：转换为蛇形命名 (snake_case)", hint: "命名风格转换", run: func() { a.runEditorCommand(editor.SnakeCase) }},
		{title: "编辑：转换为短横线命名 (kebab-case)", hint: "命名风格转换", run: func() { a.runEditorCommand(editor.KebabCase) }},
		{title: "视图：语言服务器设置", hint: "启用服务器、改启动命令", run: func() { a.settingsOpen = true; a.settingsSection = settingsLSP }},
		{title: "视图：Agent", hint: "与 Agent 对话", run: func() { a.showRightPanel("agent") }},
		{title: "视图：插件面板（原型）", hint: "插件用声明式视图树画的界面", run: func() { a.showRightPanel("plugin-demo") }},
		{title: "视图：插件面板", hint: "插件给出的面板", run: func() { a.showRightPanel("plugin") }},
		{title: "插件：安装插件包…", hint: "从文件或网址装一个插件", run: a.choosePluginPackage},
		{title: "插件：从网址安装…", hint: "下载 zip 或 tar.gz 的插件包", run: func() { a.pluginURL = &pluginURLPrompt{} }},
		{title: "插件：插件商店…", hint: "从索引里找插件、安装与更新", run: func() { a.settingsOpen = true; a.settingsSection = settingsPlugin }},
		{title: "任务：在终端运行当前脚本", hint: "Python、Shell 或 PowerShell，使用项目目录", run: a.runCurrentScript},
		{title: "任务：运行命令…", hint: "在项目目录中运行命令", run: func() { a.showLeftPanel("tasks") }},
		{title: "任务：Go 构建（go build ./...）", hint: "在项目目录中构建全部包", run: func() { a.runNamedTask("go build ./...") }},
		{title: "任务：Go 测试（go test ./...）", hint: "在项目目录中运行全部测试", run: func() { a.runNamedTask("go test ./...") }},
		{title: "视图：切换侧栏", hint: "显示或隐藏文件树", run: func() { a.togglePanel(&a.sidebar) }},
		{title: "视图：切换终端", hint: "显示或隐藏终端面板", run: a.toggleTerminal},
		{title: "视图：切换右侧面板", hint: "显示或隐藏大纲与 Agent", run: func() { a.togglePanel(&a.rightPanel) }},
		{title: "视图：拆分编辑器", hint: "CmdOrCtrl+\\，左右两栏各一个文件", run: a.splitEditor},
		{title: "视图：移动到另一栏", hint: "把当前标签页放到另一侧的编辑器", run: a.moveTabToNextPane},
		{title: "视图：缩略图", hint: "在编辑器右侧显示或隐藏整份文件的缩略图", run: func() { a.minimap = !a.minimap }},
		{title: "视图：专注模式", hint: "隐藏工具窗，只留编辑器", run: func() { a.zen = !a.zen }},
		{title: "视图：切换明暗主题", hint: "在同一套主题的浅色与深色之间切换", run: a.toggleDark},
		{title: "视图：自动换行", hint: "长行是否折行显示", run: func() { a.wrap = !a.wrap }},
		{title: "视图：刷新文件树与仓库", hint: "重新读取目录和 Git 状态", run: func() { a.refreshIndex(); a.loadDir(a.root); a.refreshGit() }},
		{title: "视图：折叠文件树全部目录", hint: "收起所有已展开的文件夹", run: a.collapseAllFolders},
		{title: "终端：新建终端", hint: "在项目目录启动 shell", run: a.newTerminal},
		{title: "终端：搜索终端输出", hint: "CmdOrCtrl+F，搜索当前终端屏幕与回滚记录", run: a.toggleTerminalSearch},
		{title: "终端：拆分或合并终端", hint: "在右侧新建终端，或将两栏恢复为独立标签", run: a.splitTerminal},
		{title: "Git：提交已暂存的更改", hint: "使用暂存区内容创建提交", run: func() { a.showLeftPanel("commit") }},
		{title: "Git：使用 AI 生成提交信息", hint: "调用已配置的 ACP Agent 根据当前更改生成 Commit Message", run: a.generateAICommitMessage},
		{title: "Git：切换更改列表的目录树视图", hint: "在扁平列表与按目录树分组视图之间切换", run: func() { a.commitTreeMode = !a.commitTreeMode }},
		{title: "Git：暂存全部更改", hint: "git add -A", run: a.stageAllChanges},
		{title: "Git：取消暂存全部更改", hint: "git reset HEAD", run: a.unstageAllChanges},
		{title: "Git：提交并推送", hint: "提交更改并立即推送到远端", run: func() { a.performCommit(true) }},
		{title: "Git：切换修改上次提交 (Amend)", hint: "修改最近一次提交并回填提交信息", run: a.toggleCommitAmend},
		{title: "Git：撤销上次提交（保留暂存）", hint: "git reset --soft HEAD~1 并恢复提交信息", run: a.undoLastCommit},
		{title: "Git：储藏更改…", hint: "git stash push，暂存工作区修改", run: func() { a.openStashPrompt(false) }},
		{title: "Git：管理储藏…", hint: "查看、应用、弹出或删除 Git 储藏", run: a.openStashList},
		{title: "Git：查看当前文件历史", hint: "按文件路径过滤提交历史（含重命名追踪）", run: a.openActiveFileHistory},
		{title: "Git：切换行内 Git Blame", hint: "在当前行尾显示或隐藏最后修改者与提交摘要", run: a.toggleInlineBlame},
		{title: "Git：下一个变更块", hint: "在编辑器或 Diff 视图跳到下一处修改", run: func() { a.stepDiffHunk(1) }},
		{title: "Git：上一个变更块", hint: "在编辑器或 Diff 视图跳到上一处修改", run: func() { a.stepDiffHunk(-1) }},
		{title: "Git：撤销当前变更块", hint: "还原当前光标或 Diff 中的变更块", run: a.revertCurrentHunk},
		{title: "Git：当前文件与分支或修订比较…", hint: "选择分支、标签或提交哈希与本地文件对比", run: a.showCompareFileWithRef},
		{title: "Git：与剪贴板比较", hint: "将当前文件或选区与剪贴板内容对比", run: a.compareWithClipboard},
		{title: "Git：管理标签 (Tags)…", hint: "查看、创建、检出、推送或删除 Git 标签", run: a.openTagsManager},
		{title: "Git：管理远端仓库 (Remotes)…", hint: "查看、添加、修改地址、获取或移除 Git 远端", run: a.openRemotesManager},
		{title: "Git：自动解决简单冲突", hint: "自动合并两侧改动不重叠的合并冲突块", run: func() { a.resolveSimpleConflicts(a.active()) }},
		{title: "审查：添加审查批注…", hint: "CmdOrCtrl+Shift+M，对当前选中行写审查意见", run: a.addEditorReviewComment},
		{title: "审查：发送审查批注到 Agent", hint: "将收集的 Diff / 代码批注汇总填入 Agent 对话框", run: a.sendReviewCommentsToAgent},
		{title: "审查：发送审查批注到终端", hint: "将收集的审查批注粘贴到当前终端（不自动回车）", run: a.sendReviewCommentsToTerminal},
		{title: "审查：复制审查批注", hint: "复制所有审查批注到剪贴板", run: a.copyReviewComments},
		{title: "Git：查看日志", hint: "提交图、筛选与文件变更", run: a.showLog},
		{title: "GitHub：打开 PR 与 Issue 面板", hint: "使用 gh CLI 查看、审阅和评论 PR 与 Issue", run: func() { a.showLeftPanel("github"); a.loadGitHub() }},
		{title: "GitHub：新建 Issue…", hint: "创建新的 GitHub Issue", run: func() { a.showLeftPanel("github"); a.gh.newIssueOpen = true }},
		{title: "Git：" + reviewTitle, hint: "查看工作区和暂存区差异，按块暂存或取消暂存", run: a.openReview},
		{title: "Git：查看当前行的提交", hint: "Blame · 打开最后修改此行的提交差异", run: a.openLineCommit},
		{title: "Git：与分支比较…", hint: "自与另一分支分叉以来的提交与工作区更改", run: a.showCompare},
		{title: "视图：问题", hint: "代码里的问题列表", run: func() { a.showBottomPanel("problems") }},
		{title: "代码：TODO 与 FIXME", hint: "扫描工作区 TODO、FIXME 和 XXX 注释", run: a.showTodos},
		{title: "HTTP：运行当前请求", hint: "在 .http 或 .rest 文件中运行光标所在请求", run: a.runHTTPAtCursor},
		{title: "调试：开始或继续", hint: "F5，运行选中的调试配置", run: a.debugContinue},
		{title: "调试：暂停", hint: "F6，停在当前行", run: func() {
			if a.debug != nil {
				a.debug.pause()
			}
		}},
		{title: "调试：单步跳过", hint: "F10", run: func() { a.debugStep("next") }},
		{title: "调试：单步进入", hint: "F11", run: func() { a.debugStep("stepIn") }},
		{title: "调试：单步跳出", hint: "Shift+F11", run: func() { a.debugStep("stepOut") }},
		{title: "调试：停止", hint: "Shift+F5，结束程序与适配器", run: a.debugStop},
		{title: "调试：切换断点", hint: "F9，当前行", run: a.debugToggleHere},
		{title: "调试：计算所选表达式", hint: "在暂停的帧中计算编辑器选区", run: a.debugEvaluateSelection},
		{title: "调试：面板", hint: "调用栈、变量与输出", run: func() { a.showBottomPanel("debug") }},
		{title: "调试：生成 launch.json…", hint: "把调试器给的默认配置写进 .vscode/launch.json", run: a.dapWriteLaunchJSON},
		{title: "调试：安装调试工具…", hint: "按调试器说明安装 dlv 等工具", run: func() {
			a.showBottomPanel("debug")
			a.debugInstallOpen = true
		}},
		{title: "Git：切换分支…", hint: "搜索分支与 Git 操作", run: func() { a.branchMenuOpen = true; a.loadBranches() }},
		{title: "Git：新建分支…", hint: "创建并切换到一个新分支", run: func() { a.branchPrompt = &branchPrompt{} }},
		{title: "Git：新建 Worktree…", hint: "为新分支或现有分支创建独立工作目录", run: a.openWorktreePrompt},
		{title: "环境：打开 Dev Container…", hint: "读取 .devcontainer/devcontainer.json，启动容器并连接", run: a.chooseDevcontainer},
		{title: "环境：端口转发", hint: "把容器或远程主机的端口带到本机", run: func() { a.showBottomPanel("ports") }},
		{title: "Git：检出标签或修订…", hint: "检出标签、提交或远程分支", run: func() { a.revisionPrompt = &revisionPrompt{} }},
	}
	if a.active() != nil {
		list = append(list, command{title: "文件：重新加载当前文件", hint: "放弃窗口中的内容并读取磁盘版本", run: func() {
			if tab := a.active(); tab != nil {
				a.reloadFile(tab)
			}
		}})
	}
	// The commands the plugins bring, as the editor's own.
	return append(list, a.pluginCommands()...)
}

// matchCommands keeps the commands whose title or hint holds the query, the
// ones whose words hold it in order first, the ones used often ahead.
func matchCommands(commands []command, query string, uses map[string]int) []command {
	ordered := append([]command(nil), commands...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return uses[ordered[i].title] > uses[ordered[j].title]
	})
	commands = ordered
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return commands
	}
	exact := []command{}
	fuzzy := []command{}
	for _, c := range commands {
		title := strings.ToLower(c.title)
		if strings.Contains(title, query) {
			exact = append(exact, c)
			continue
		}
		if strings.Contains(strings.ToLower(c.hint), query) {
			exact = append(exact, c)
			continue
		}
		needle := []rune(query)
		next := 0
		for _, r := range title {
			if next < len(needle) && r == needle[next] {
				next++
			}
		}
		if next == len(needle) {
			fuzzy = append(fuzzy, c)
		}
	}
	return append(exact, fuzzy...)
}

// runPaletteCommand runs the chosen command and closes the palette.
func (a *app) runPaletteCommand(matches []command, index int) {
	if index < 0 || index >= len(matches) {
		return
	}
	a.paletteOpen = false
	a.paletteQuery = ""
	matches[index].run()
}

// Keep the results and their scroll position with the search field. A new
// query starts at the first match. The list handles keys when it has focus.
func pickerList(input ui.Element, query string, selected *int, count int) *ui.ListState {
	type results struct {
		query string
		list  ui.ListState
	}
	r := ui.Local(input, "results", func() results { return results{} })
	if r.list.Selected == nil || r.query != query {
		*selected = 0
		r.query, r.list = query, ui.ListState{Selected: selected}
	}
	if *selected < 0 || *selected >= count {
		r.list.Choose(max(0, min(*selected, count-1)))
	}
	if count > 0 {
		switch {
		case input.Shortcut(0, ui.KeyDown):
			r.list.Choose(min(*selected+1, count-1))
		case input.Shortcut(0, ui.KeyUp):
			r.list.Choose(max(*selected-1, 0))
		default:
			return &r.list
		}
		r.list.ScrollIntoView(*selected)
	}
	return &r.list
}

func pickerSubmitted(input, list ui.Element, selected, count int) bool {
	return selected >= 0 && selected < count && (input.Submitted() || list.Submitted())
}

func (a *app) paletteView(c *ui.Context, p palette) {
	if !a.paletteOpen {
		return
	}
	matches := matchCommands(a.commands(), a.paletteQuery, a.commandUses)
	run := func(index int) {
		if index >= 0 && index < len(matches) {
			a.useCommand(matches[index].title)
		}
		a.runPaletteCommand(matches, index)
	}
	w, h := c.Size()
	ui.Modal(c, &a.paletteOpen, func() {
		ui.Column(c).Width(min(640, w-72)).Padding(16).Gap(8).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, "命令面板").FontSize(13).FontWeight(650).Grow(1)
				ui.Textf(c, "%d 条命令", len(matches)).FontSize(10).TextColor(p.muted)
			})
			input := ui.TextInput(c, &a.paletteQuery).FillWidth().Placeholder("搜索命令、类别或快捷键…").Label("命令面板").AutoFocus()
			if len(matches) == 0 {
				ui.Text(c, "没有匹配的命令").FontSize(12).TextColor(p.muted)
				ui.Text(c, "试试命令名称、类别或快捷键").FontSize(10).TextColor(p.muted)
				return
			}
			state := pickerList(input, a.paletteQuery, &a.paletteSelected, len(matches))
			state.SelectionColor, state.SelectionTextColor = p.selected, p.text
			state.Key = func(i int) any { return matches[i].title }
			state.Label = func(i int) string { return matches[i].title }
			list := ui.List(c, state, len(matches), func(i int) {
				item := matches[i]
				category, name := commandParts(item.title)
				b := ui.Row(c).FillWidth().Height(42).Padding(4, 8).Radius(5).Label(item.title)
				if b.Hovered() {
					b.Background(p.edge)
				}
				b.Children(func() {
					ui.Column(c).FillWidth().Gap(2).Children(func() {
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, category).FontSize(9.5).TextColor(p.accent).Width(62).SingleLine().Ellipsis("…")
							ui.Text(c, name).FontSize(12.5).TextColor(p.text).Grow(1).SingleLine().Ellipsis("…")
						})
						if item.hint != "" {
							ui.Text(c, item.hint).FontSize(10).TextColor(p.muted).SingleLine().Ellipsis("…")
						}
					})
				})
			}).MaxHeight(min(370, h-196))
			if pickerSubmitted(input, list, a.paletteSelected, len(matches)) {
				run(a.paletteSelected)
			}
			ui.Textf(c, "↑↓ 选择 · Enter 执行 · Esc 关闭 · %d 条结果", len(matches)).FontSize(10).TextColor(p.muted)
		})
	})
}
