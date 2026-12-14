package main

import (
	"hash/fnv"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"vael/internal/core"
	"vael/internal/workspace"
)

// projectPrompt is the dialog that creates a project: a folder of a name
// in a parent folder.
type projectPrompt struct {
	name, parent, err string
}

// clonePrompt is the dialog that clones a repository.
type clonePrompt struct {
	url, parent, name, err string
}

// projectBadge uses the project's name so the same project keeps its badge
// across machines and language changes.
func (a *app) projectBadge(root string) (string, ui.Color, bool) {
	name := filepath.Base(filepath.Clean(root))
	if name == "." || name == string(filepath.Separator) || name == "" {
		name = root
	}
	letters := make([]rune, 0, 2)
	for _, word := range strings.FieldsFunc(name, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		for _, letter := range word {
			letters = append(letters, unicode.ToUpper(letter))
			break
		}
		if len(letters) == 2 {
			break
		}
	}
	if len(letters) == 0 {
		for _, letter := range name {
			if unicode.IsLetter(letter) || unicode.IsDigit(letter) {
				letters = append(letters, unicode.ToUpper(letter))
				break
			}
		}
	}
	if len(letters) == 0 {
		return "", ui.Color{}, false
	}
	var initials strings.Builder
	for _, letter := range letters {
		initials.WriteRune(letter)
	}
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(strings.ToLower(name)))
	colors := []string{"#5b6ee1", "#b07219", "#008b8b", "#9b59b6", "#d35400", "#2874a6", "#6c8e3b", "#ad4e68"}
	return initials.String(), ui.Hex(colors[hash.Sum32()%uint32(len(colors))]), true
}

// projectBadgeView draws the badge of a project, or a folder when its
// language is not known.
func (a *app) projectBadgeView(c *ui.Context, p palette, root string) {
	text, color, ok := a.projectBadge(a.badgeRoot(root))
	if !ok {
		ui.Icon(c, folderIcon).Size(14, 14).TextColor(p.accent)
		return
	}
	ui.Box(c).Size(20, 20).Radius(4).Background(color).Center().Children(func() {
		ui.Text(c, text).FontSize(8.5).FontWeight(750).TextColor(ui.Hex("#ffffff"))
	})
}

// Keep the title bar and a margin around its popovers visible. Only the
// list yields space when a menu has more rows than the window can show.
func titleMenu(c *ui.Context, width float32) ui.Element {
	w, h := c.Size()
	return ui.Column(c).Width(min(width, w-32)).MaxHeight(min(560, h-64)).Padding(6).Gap(2)
}

func titleMenuList(c *ui.Context) ui.Element {
	return ui.Scroll(c).FillWidth().MinHeight(0).Shrink(1).Padding(0, 8, 0, 0).Gap(2)
}

// menuRow is a row of a popup menu: an icon, a label, and a hint at the
// end.
func menuRow(c *ui.Context, p palette, icon *ui.SVG, label, hint string, fn func()) {
	b := ui.ButtonBase(c).FillWidth().Height(26).Padding(0, 6).Radius(5).Gap(6).AlignItems(ui.Center).Label(label)
	if b.Hovered() {
		b.Background(p.edge)
	}
	b.Children(func() {
		ui.Icon(c, icon).Size(13, 13).TextColor(p.muted)
		ui.Text(c, label).FontSize(12).TextColor(p.text).Grow(1).SingleLine().Ellipsis("…")
		if hint != "" {
			ui.Text(c, hint).FontSize(10).TextColor(p.muted)
		}
	})
	if b.Clicked() {
		fn()
	}
}

// menuHeader is the title of a section of a popup menu.
func menuHeader(c *ui.Context, p palette, text string) {
	ui.Text(c, text).FontSize(10).FontWeight(650).TextColor(p.muted).Padding(4, 6, 1, 6)
}

// projectRow is a project of the switcher: its badge, name and path.
func (a *app) projectRow(c *ui.Context, p palette, e workspace.Environment, current bool) {
	name := a.projectRowName(e, current)
	detail := e.Root
	if e.Kind != "" {
		detail = strings.ToUpper(e.Kind) + " · " + e.Target + " · " + e.Root
	}
	label := "切换项目：" + detail
	if current {
		label = "当前项目：" + detail
	}
	b := ui.ButtonBase(c).FillWidth().Height(36).Padding(0, 6).Radius(5).Gap(6).AlignItems(ui.Center).Label(label)
	b.Tooltip(detail)
	if current {
		b.Background(p.selected)
	} else if b.Hovered() {
		b.Background(p.edge)
	}
	b.Children(func() {
		a.projectBadgeView(c, p, e.Root)
		ui.Column(c).Grow(1).Children(func() {
			ui.Text(c, name).FontSize(12).TextColor(p.text).SingleLine().Ellipsis("…").TruncateMiddle()
			ui.Text(c, detail).FontSize(9.5).TextColor(p.muted).SingleLine().Ellipsis("…").TruncateMiddle()
		})
		if current {
			ui.Icon(c, checkIcon).Size(12, 12).TextColor(p.accent)
		}
	})
	if b.Clicked() {
		if current {
			return
		}
		a.projectMenuOpen = false
		a.openProjectAt(e.Root, e)
	}
}

// projectRowName is what the switcher calls a project: the repository and
// its worktree when the project is one of its worktrees, so that a worktree
// keeps the name of the project it belongs to.
func (a *app) projectRowName(e workspace.Environment, current bool) string {
	if current && a.root != "" {
		if name, ok := a.linkedWorktreeName(); ok {
			return a.repoName() + " · " + name
		}
	}
	if name, ok := worktreeProjectName(e.Root); ok {
		return name
	}
	name := filepath.Base(e.Root)
	if name == "." || name == string(filepath.Separator) || name == "" {
		name = e.Root
	}
	return name
}

// badgeRoot is the root whose name the badge of a project uses: the main
// worktree of its repository, so that every worktree keeps the same badge.
func (a *app) badgeRoot(root string) string {
	if a.root != "" && filepath.Clean(root) == filepath.Clean(a.root) && len(a.worktrees) > 0 {
		return a.worktrees[0].Path
	}
	if name, ok := worktreeProjectName(root); ok {
		return name
	}
	return root
}

// isCurrentWorktree tells whether a folder is a worktree of the repository
// the project is open in, which the worktree switcher already offers.
func (a *app) isCurrentWorktree(root string) bool {
	for _, worktree := range a.worktrees {
		if filepath.Clean(worktree.Path) == filepath.Clean(root) {
			return true
		}
	}
	return false
}

// recentProjects are the projects opened lately, without the worktrees of
// the one that is open: the worktree switcher offers those.
func (a *app) recentProjects(limit int) []workspace.Environment {
	recent := make([]workspace.Environment, 0, len(a.environments.Recent))
	current := a.currentEnvironment()
	for _, e := range a.environments.Recent {
		if a.root != "" && e.Key() == current.Key() {
			continue
		}
		if a.isCurrentWorktree(e.Root) {
			continue
		}
		recent = append(recent, e)
		if len(recent) == limit {
			break
		}
	}
	return recent
}

// sameEnvironment tells whether a saved environment is the one the project
// is open in, so that opening another folder in it needs no new core.
func (a *app) sameEnvironment(e workspace.Environment) bool {
	current := a.currentEnvironment()
	if e.Kind != current.Kind {
		return false
	}
	if e.Kind == "" {
		return true
	}
	return e.Target == current.Target && e.DockerHost == current.DockerHost &&
		e.Auth == current.Auth && e.KeyPath == current.KeyPath && e.Port == current.Port &&
		e.Binary == current.Binary
}

// openProjectAt opens a folder in the environment it belongs to, reusing
// the core that is connected when that is the same environment. Switching
// between the worktrees of a repository then needs no reconnect.
func (a *app) openProjectAt(root string, e workspace.Environment) {
	if root == "" || (a.root != "" && filepath.Clean(root) == filepath.Clean(a.root)) {
		return
	}
	if a.dirty() {
		a.confirm = &confirmation{
			title:   "切换项目？",
			message: "切换会关闭当前文件并丢弃未保存的修改。",
			action:  func() { a.openProjectAtForced(root, e) },
		}
		return
	}
	a.openProjectAtForced(root, e)
}

func (a *app) openProjectAtForced(root string, e workspace.Environment) {
	if a.sameEnvironment(e) && a.backend != nil && !a.disconnected {
		connection := a.connection
		if connection != nil {
			copied := *connection
			copied.Root = root
			connection = &copied
		}
		a.useProject(a.backend, connection, root)
		return
	}
	if e.Kind != "" {
		a.connectEnvironment(core.Connection{
			Kind: e.Kind, Target: e.Target, Root: root, Binary: e.Binary,
			Auth: e.Auth, KeyPath: e.KeyPath, DockerHost: e.DockerHost, Port: e.Port,
		}, true)
		return
	}
	a.openProjectLocal(root, true)
}

// projectMenu is the switcher of projects, as an IDE's: the ways to open
// one, the project that is open, and the ones opened lately.
func (a *app) projectMenu(c *ui.Context, p palette) {
	current := a.currentEnvironment()
	titleMenu(c, 340).Children(func() {
		menuRow(c, p, plusIcon, "新建项目…", "", func() {
			a.projectMenuOpen = false
			a.openProjectPrompt()
		})
		menuRow(c, p, folderIcon, "打开…", "", func() {
			a.projectMenuOpen = false
			a.chooseProject()
		})
		menuRow(c, p, gitIcon, "克隆仓库…", "", func() {
			a.projectMenuOpen = false
			a.openClonePrompt()
		})
		ui.Divider(c)
		menuHeader(c, p, "打开的项目")
		if a.root != "" {
			a.projectRow(c, p, current, true)
		} else {
			ui.Text(c, "还没有打开项目").FontSize(11).TextColor(p.muted).Padding(6, 6, 3, 6)
		}
		recent := a.recentProjects(6)
		if len(recent) > 0 {
			ui.Divider(c)
			menuHeader(c, p, "最近的项目")
			titleMenuList(c).Children(func() {
				for _, e := range recent {
					a.projectRow(c, p, e, false)
				}
			})
		}
	})
}

// openProjectPrompt opens the dialog that creates a project, in the folder
// of the project that is open, or in the home folder.
func (a *app) openProjectPrompt() {
	a.projectPrompt = &projectPrompt{parent: a.parentFolder()}
}

// parentFolder is the folder a project is made or cloned in: next to the
// project that is open, or the home folder.
func (a *app) parentFolder() string {
	root := a.root
	if a.connection != nil {
		root = a.connection.Root
	}
	parent := ""
	if root != "" {
		parent = filepath.Dir(root)
	}
	if parent == "" || parent == "." {
		parent, _ = os.UserHomeDir()
	}
	return parent
}

// createProject makes the folder of the new project and opens it.
func (a *app) createProject(prompt *projectPrompt) {
	prompt.err = ""
	name := strings.TrimSpace(prompt.name)
	if name == "" {
		prompt.err = "请输入项目名称。"
		return
	}
	if strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		prompt.err = "项目名称不能包含路径分隔符。"
		return
	}
	parent := strings.TrimSpace(prompt.parent)
	if parent == "" {
		prompt.err = "请选择项目位置。"
		return
	}
	if a.connection != nil {
		// The folder is made where the core runs, and the editor connects
		// to it there.
		conn := *a.connection
		generation := a.generation
		backend := a.backend
		ctx := a.projectCtx
		go func() {
			err := backend.Create(ctx, parent, name, true)
			a.update(func() {
				if generation != a.generation {
					return
				}
				a.report(err)
				if err != nil {
					return
				}
				conn.Root = path.Join(parent, name)
				a.connectEnvironment(conn)
			})
		}()
		return
	}
	dir := filepath.Join(parent, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		prompt.err = err.Error()
		return
	}
	a.openProject(dir)
}

// parentField is the folder a project is made or cloned in: a text field
// in a remote environment, where the native picker cannot reach, and the
// path with a picker on this machine.
func (a *app) parentField(c *ui.Context, p palette, parent *string, title string) {
	if a.connection != nil {
		ui.TextInput(c, parent).FillWidth().Placeholder("/home/user/projects").Label(title)
		return
	}
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, *parent).FontSize(12).TextColor(p.text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").TruncateMiddle().Tooltip(*parent)
		if ui.Button(c, "选择…").Clicked() {
			go func() {
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: title, Directory: true})
				a.update(func() {
					a.report(err)
					if len(paths) > 0 {
						*parent = paths[0]
					}
				})
			}()
		}
	})
}

// Keep the title and actions outside the scrolling fields. A long Git error
// gets its own bounded area so it cannot push the actions off screen.
func projectForm(c *ui.Context, p palette, title, action, message string, busy bool, fields func() bool) (submit, cancel bool) {
	open := true
	ui.Modal(c, &open, func() {
		w, h := c.Size()
		margin := c.Theme().Space(20) // Modal's window insets and panel padding on both sides.
		ui.Column(c).Width(min(480, w-margin)).MaxHeight(h - margin).Gap(12).Children(func() {
			ui.Text(c, title).FontSize(17).FontWeight(650).TextColor(p.text)
			ui.Scroll(c).FillWidth().MinHeight(0).Shrink(1).Padding(3, 10, 3, 3).Gap(7).Children(func() {
				submit = fields()
			})
			if message != "" {
				ui.Scroll(c).Key(message).FillWidth().Shrink(0).MaxHeight(min(72, h/6)).Children(func() {
					ui.Text(c, message).FillWidth().Padding(0, 10, 0, 0).FontSize(11.5).TextColor(p.danger)
				})
			}
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, "取消").Clicked() {
					open = false
				}
				if ui.PrimaryButton(c, action).Disabled(busy).Clicked() {
					submit = true
				}
			})
		})
	})
	return open && submit && !busy, !open
}

func (a *app) projectPromptView(c *ui.Context, p palette) {
	prompt := a.projectPrompt
	if prompt == nil {
		return
	}
	submit, cancel := projectForm(c, p, "新建项目", "创建", prompt.err, false, func() bool {
		ui.Text(c, "项目名称").FontSize(11).TextColor(p.muted)
		input := ui.TextInput(c, &prompt.name).FillWidth().Placeholder("my-project").Label("项目名称").AutoFocus()
		ui.Text(c, "位置").FontSize(11).TextColor(p.muted)
		a.parentField(c, p, &prompt.parent, "选择项目位置")
		return input.Submitted()
	})
	if submit {
		a.createProject(prompt)
	}
	if cancel || submit && prompt.err == "" {
		a.projectPrompt = nil
	}
}

// openClonePrompt opens the dialog that clones a repository, into the
// folder of the project that is open, or the home folder.
func (a *app) openClonePrompt() {
	a.clonePrompt = &clonePrompt{parent: a.parentFolder()}
}

// cloneName is the folder a repository is cloned into: its name without
// the .git suffix.
func cloneName(url string) string {
	url = strings.TrimRight(strings.TrimSpace(url), "/")
	url = strings.TrimSuffix(url, ".git")
	name := filepath.Base(url)
	if name == "." || name == "/" || name == "" {
		return "repository"
	}
	return name
}

// cloneRepository clones a repository into the folder of the dialog, and
// opens it.
func (a *app) cloneRepository(prompt *clonePrompt) {
	prompt.err = ""
	url := strings.TrimSpace(prompt.url)
	if url == "" {
		prompt.err = "请输入仓库地址。"
		return
	}
	name := strings.TrimSpace(prompt.name)
	if name == "" {
		name = cloneName(url)
	}
	if strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		prompt.err = "目标文件夹名称不能包含路径分隔符。"
		return
	}
	parent := strings.TrimSpace(prompt.parent)
	if parent == "" {
		prompt.err = "请选择克隆位置。"
		return
	}
	conn := a.connection
	generation := a.generation
	backend := a.backend
	ctx := a.projectCtx
	a.message = "正在克隆 " + url + "…"
	go func() {
		dir, err := backend.Clone(ctx, parent, url, name)
		a.update(func() {
			if generation != a.generation {
				return
			}
			a.report(err)
			if err != nil {
				return
			}
			a.message = "已克隆到 " + dir
			if conn != nil {
				next := *conn
				next.Root = dir
				a.connectEnvironment(next)
				return
			}
			a.openProject(dir)
		})
	}()
}

func (a *app) clonePromptView(c *ui.Context, p palette) {
	prompt := a.clonePrompt
	if prompt == nil {
		return
	}
	submit, cancel := projectForm(c, p, "克隆仓库", "克隆", prompt.err, false, func() bool {
		ui.Text(c, "仓库地址").FontSize(11).TextColor(p.muted)
		url := ui.TextInput(c, &prompt.url).FillWidth().Placeholder("https://github.com/user/repo.git").Label("仓库地址").AutoFocus()
		ui.Text(c, "克隆到").FontSize(11).TextColor(p.muted)
		a.parentField(c, p, &prompt.parent, "选择克隆位置")
		ui.Text(c, "文件夹名称").FontSize(11).TextColor(p.muted)
		ui.TextInput(c, &prompt.name).FillWidth().Placeholder("留空则使用仓库名").Label("文件夹名称")
		return url.Submitted()
	})
	if submit {
		a.cloneRepository(prompt)
	}
	if cancel || submit && prompt.err == "" {
		a.clonePrompt = nil
	}
}
