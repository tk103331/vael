package main

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"vael/internal/core"
	"vael/internal/workspace"
)

const editorFind = editor.Find

type fileTab struct {
	path, original string
	state          *editor.State
	// chat is the agent conversation this tab shows, rather than a file.
	chat       *chatTab
	diff         *editor.DiffState
	diffFile     string
	diffSavePath string
	diffOriginal string
	diffSaving   bool
	commitDiff   *commitDiff
	saving     bool
	// view says how the tab shows its file: the editable text, a
	// Markdown preview of it, a picture, or the file's bytes. A picture
	// and a byte view have no editor state.
	view          tabView
	inlinePreview bool
	htmlPreview   *mygo.WebView
	htmlVersion   uint64
	image         ui.ImageSource
	viewport      imageViewport
	markdown      markdownPreviewState
	outline       documentOutline
	svg           *ui.SVG
	svgVersion    uint64
	svgErr        string
	bytes         []byte
	video         *ui.VideoPlayer
	// hex is the dump of bytes, made once when the byte view first
	// shows.
	hex     string
	hexDone bool
	// The conflicts read from the buffer, kept for its version.
	conflictKnown   bool
	conflictVersion uint64
	conflictBlocks  []conflictBlock
	// preview says the tab is the one a single click opened: the next
	// preview takes its place until the file is edited or opened for
	// good.
	preview bool
	// languageOverride holds a manual language selection ("" = auto-detect,
	// "plain" = plain text, or an editor language name).
	languageOverride string
	// untitled marks an in-memory scratch buffer that has not been saved to disk yet.
	untitled           bool
	autoLangCheckedVer uint64
	mdStatsVersion     uint64
	mdStatsDone        bool
	mdWords, mdMinutes int
	jsonl              jsonlState
	// ghItem is a GitHub issue or pull request shown in this tab.
	ghItem *githubTab
	// The indentation of the text, cached for the buffer version it was
	// read from.
	indentTabs    bool
	indentWidth   int
	indentVersion uint64
	indentDone    bool
	// autoSaveAt is the version of the text the automatic save is waiting
	// on: a newer one waits for a save of its own.
	autoSaveAt uint64
	// The minimap's ink, read once for the version of the text and the
	// rows it was read for, and the height it was last drawn at, so that a
	// click can tell which line it was at.
	miniBuffer  *editor.Buffer
	miniVersion uint64
	miniRows    int
	miniInk     []miniLineInk
	miniHeight  float32
	miniContent float32
}
type remoteProjectPicker struct {
	path    string
	entries []workspace.Entry
	loading bool
	err     string
}
type namePrompt struct {
	name      string
	dir       string
	directory bool
}
type confirmation struct {
	title, message string
	action         func()
}
type chatRenamePrompt struct {
	tab     *chatTab
	session string
	agent   string
	value   string
}
type pluginURLPrompt struct {
	url, sum string
}
type app struct {
	closed                           atomic.Bool
	dispatch                         func(func())
	projectCtx                       context.Context
	projectCancel                    context.CancelFunc
	connectionCancel                 context.CancelFunc
	connectionVersion                int
	disconnected                     bool
	connectionError                  string
	environments                     workspace.Environments
	environmentsPath                 string
	profileName                      string
	backend                          *core.Client
	connection                       *core.Connection
	connectionPrompt                 *core.Connection
	connecting                       bool
	connectionPort                   string
	connectionStep                   string
	connectionFail                   string
	connectionPick                   string
	dockerContainers                 []core.DockerContainer
	dockerContainersHost             string
	dockerContainersLoading          bool
	dockerContainersError            string
	dockerContainersVersion          int
	reconnectTimer                   *time.Timer
	forwards                         []*portForward
	forwardLocal, forwardRemote      string
	forwardHost                      string
	pendingForwardPorts              []int
	pendingForwards                  []workspace.PortForward
	devcontainerPrompt               *devcontainerPrompt
	reconnectAttempt                 int
	reconnectOff                     bool
	connectForReconnect              func(context.Context, core.Connection) (*core.Client, error)
	fontSize                         float32
	pendingSession                   *workspace.Session
	pendingLaunchFiles               []launchFile
	pendingNewFiles                  []string
	watchMu                          sync.Mutex
	watchPaths                       []string
	watchBefore                      map[string]workspace.Stamp
	stamps                           map[string]workspace.Stamp
	stale                            map[string]string
	watchVersion                     int
	settingsOpen                     bool
	projectMenuOpen                  bool
	projectPrompt                    *projectPrompt
	projectOpenPrompt                *projectOpenPrompt
	remoteProjectPicker              *remoteProjectPicker
	clonePrompt                      *clonePrompt
	branchMenuOpen                   bool
	worktreeMenuOpen                 bool
	branchLocalOpen                  bool
	branchRemoteOpen                 bool
	branchQuery                      string
	branchActionKey                  string
	remoteBranches                   []string
	upstream                         string
	branchAhead, branchBehind        int
	recentBranches                   []string
	branchPrompt                     *branchPrompt
	branchRenamePrompt               *branchRenamePrompt
	revisionPrompt                   *revisionPrompt
	compareOpen                      bool
	compareQuery                     string
	compareSelected                  int
	compareShown                     string
	recentFiles                      []string
	recentOpen                       bool
	recentQuery                      string
	recentSelected                   int
	zen                              bool
	paletteOpen                      bool
	paletteQuery                     string
	renameTarget                     string
	renameValue                      string
	deleteTarget                     string
	task                             task
	taskCommand                      string
	taskConfigName                   string
	detectedRunConfigs               []workspace.RunConfiguration
	runConfigurations                workspace.RunConfigurationStore
	gitOperation                     string
	gitOperationRequest              int
	gitStatusRequest                 int
	taskHistory                      []string
	taskCancel                       context.CancelFunc
	taskDetectCancel                 context.CancelFunc
	symbols                          []workspace.Symbol
	symbolsLoading                   bool
	onSymbols                        func()
	symbolQuery                      string
	index                            workspace.FileIndex
	indexing                         bool
	indexCancel                      context.CancelFunc
	indexVersion                     int
	quickOpen                        bool
	quickQuery                       string
	quickSelected                    int
	paletteSelected                  int
	commandUses                      map[string]int
	searchQuery                      string
	searchPath                       string
	savedSearches                    []workspace.SavedSearch
	searchCase, searchWholeWord      bool
	searchRegex, searching           bool
	replacing                        bool
	replaceWith                      string
	searchResults                    workspace.SearchResults
	searchCancel                     context.CancelFunc
	searchVersion                    int
	sideWidth, editorShare           float32
	win                              *mygo.Window
	root                             string
	compactFolders                   bool
	entries                          map[string][]workspace.Entry
	expanded                         map[string]bool
	loading                          map[string]bool
	tabs                             []*fileTab
	selected                         int
	leftTabs                         []*fileTab
	leftSelected                     int
	rightTabs                        []*fileTab
	rightSelected                    int
	terms                            []*shellTab
	termSelected                     int
	shellNumber                      int
	terminalTheme                    int
	sidebar, showBottom, dark, wrap  bool
	panelFocus                       string
	panelInputHandle                 ui.Handle
	sourceViews                      [2]ui.Handle
	tabSize                          int
	indent, whitespace               int
	lineHeight                       float32
	guides, autoClose, numbers       bool
	pageGuide                        int
	rightPanel                       bool
	rightShare, logShare             float32
	logBranchShare                   float32
	commitShare                      float32
	diffLayout                       editor.DiffLayout
	rightSection                     string
	bottomTab                        string
	gitTab                           string
	section, filter, message, commit string
	repo                             *workspace.Repository
	worktrees                        []workspace.Worktree
	worktreesLoading                 bool
	worktreeRequest                  int
	worktreesError                   string
	worktreePrompt                   *worktreePrompt
	worktreeLocation                 string
	worktreeChanges                  map[string]int
	gitError                         string
	branches                         []string
	branchesLoading                  bool
	branchCancel                     context.CancelFunc
	branchOpen                       bool
	commits                          []string
	commitsLoading                   bool
	commitMore                       bool
	commitQuery                      string
	commitCancel                     context.CancelFunc
	commitAmend                      bool
	commitPathFilter                 string
	commitPathIsDir                  bool
	stashes                          []stashEntry
	stashOpen                        bool
	stashLoading                     bool
	stashQuery                       string
	stashSelected                    int
	stashPrompt                      *stashCreatePrompt
	comparePickPath                  string
	diffExpandUnchanged              bool
	diffEditMode                     bool
	inlineBlame                      bool
	startupWelcome                   bool
	confirmBeforeQuit                bool
	blamePath                        string
	blameLine                        int
	blameVersion                     uint64
	blameReqID                       int
	blameTimer                       *time.Timer
	blameCancel                      context.CancelFunc
	fileCompareOpen                  bool
	fileCompareQuery                 string
	fileCompareSelected              int
	logComparePick                   string
	tagsOpen                         bool
	tagsLoading                      bool
	tagsQuery                        string
	gitTags                          []gitTagInfo
	tagNewName, tagNewMessage        string
	tagNewPush                       bool
	remotesOpen                      bool
	remotesLoading                   bool
	gitRemotes                       []gitRemoteInfo
	remoteNewName, remoteNewURL      string
	remoteEditName                   string
	crumbOpenKey                     string
	crumbDirOverride                 string
	untitledSeq                      int
	saveAsPrompt                     *saveAsPrompt
	commitTreeMode                   bool
	aiCommitBusy                     bool
	aiCommitCancel                   context.CancelFunc
	pendingLaunchDiffs               [][2]string
	reviewComments                   []reviewComment
	reviewCommentSeq                 int
	reviewDraft                      *reviewDraft
	editorReviewPrompt               *reviewDraft
	gh                               ghState
	logCommits                       []logCommit
	logShown                         []logCommit
	logShownKey                      string
	logCols                          int
	logSelected                      int
	logLoading, logLoaded            bool
	logCancel                        context.CancelFunc
	logDetail                        *logDetail
	logDetailLoading                 bool
	logDetailCancel                  context.CancelFunc
	logDetailHash                    string
	logQuery, logAuthor, logBranch   string
	logSince, logPath, logPathInput  string
	logBranchOpen, logAuthorOpen     bool
	logSinceOpen, logPathOpen        bool
	logBranchQuery                   string
	logLocalOpen, logRemoteOpen      bool
	logRemoteClosed                  map[string]bool
	logRegex, logCase                bool
	logGraphOn, logDetailOn          bool
	logFileFolded                    map[string]bool
	logBranchHidden                  bool
	agents                           workspace.Agents
	agentsPath                       string
	runConfigurationsPath            string
	chats                            workspace.Chats
	chatsPath                        string
	plugins                          []*plugin
	pluginsDir                       string
	pluginThemes                     []uiTheme
	pluginIconThemes                 []workspace.PluginIconTheme
	pluginSyntax                     []*pluginSyntax
	pluginViews                      map[string][]pluginNode
	pluginPanelPlugin                string
	pluginPanelDemo                  bool
	pluginStates                     workspace.PluginStates
	pluginStatesPath                 string
	pluginStorage                    workspace.PluginStorage
	pluginStoragePath                string
	pluginErr                        string
	pluginStore                      workspace.PluginStore
	pluginStorePath                  string
	pluginStoreLoading               bool
	pluginStoreErr                   string
	pluginStoreQuery                 string
	pluginSettingsTab                string
	lspInstallBusy                   string
	agentChosen                      string
	agentSettingsSelected            string
	agentSettingsQuery               string
	agentDefaultOpen                 bool
	agentDefaultKey                  string
	agentDefaultQuery                string
	agentProbes                      map[string]*agentProbe
	pluginDemoClick                  string
	themeID                          string
	iconID                           string
	fontFamily                       string
	activitySize                     int
	fontMenuOpen                     bool
	fontQuery                        string
	themeMenuOpen                    bool
	themeQuery                       string
	themeChoiceSelected              int
	themeChoiceShown                 string
	themeChoiceList                  ui.ListState
	iconThemeMenuOpen                bool
	iconThemeQuery                   string
	iconThemeChoiceSelected          int
	iconThemeChoiceShown             string
	iconThemeChoiceList              ui.ListState
	fontFamilies                     []ui.FontFamily
	minimap                          bool
	autoSave                         int
	trimOnSave, finalNewline         bool
	formatOnSave                     bool
	organizeImportsOnSave            bool
	fixAllOnSave                     bool
	closedTabs                       []closedTab
	languagePickerOpen               bool
	languageQuery                    string
	languageSelected                 int
	lastActive                       string
	lastActiveTab                    *fileTab
	previewTarget                    string
	navBack, navForward              []location
	navGoing                         bool
	symbolPrompt                     *symbolRename
	actions                          *actionList
	refs                             *referenceList
	lspSet                           lspSettings
	lspPath                          string
	lsps                             map[string]*lspSession
	openVersion                      uint64
	reading                          map[string]uint64
	split                            bool
	splitPath                        string
	splitPreviewPath                 string
	splitPreviewPane                 int
	splitShare                       float32
	inlinePreviewShare               float32
	focusPane                        int
	workspaceSymbolsOpen             bool
	workspaceSymbolQuery             string
	workspaceSymbolSelected          int
	lspOn                            map[string]bool
	lspMenuOpen                      bool
	lspCmd                           map[string]*string
	debug                            *dapSession
	debugLog                         []string
	problemQuery, todoQuery          string
	todoResults                      workspace.SearchResults
	todoLoading                      bool
	todoError                        string
	todoCancel                       context.CancelFunc
	todoRequest                      int
	httpResponse                     string
	httpStatus                       string
	httpRequestURL                   string
	httpDuration                     int64
	httpLoading                      bool
	httpError                        string
	httpCancel                       context.CancelFunc
	httpRequestID                    int
	debugBreaks                      dapBreaks
	debugBreakpointOptions           map[string]map[int]workspace.DebugBreakpoint
	debugBreakpointEditorOpen        bool
	debugBreakpointEdit              workspace.DebugBreakpoint
	debugWatches                     []string
	debugExceptionEnabled            map[string]bool
	debugWatchInput                  string
	debugEvalInput                   string
	debugInlineValues                bool
	debugConfigIndex                 int
	debugMenuOpen                    bool
	debugExceptionMenuOpen           bool
	debugShare                       float32
	debugPath                        string
	debugLine                        int
	toolsDir                         string
	debugInstallOpen                 bool
	debugInstallBusy                 string
	environmentInfo                  core.Info
	dapToolInstalled                 map[string]bool
	dapConfigRoot                    string
	dapConfigCache                   []dapConfig
	dapConfigLoading                 bool
	settingsSection                  string
	settingsQuery                    string
	settingsShown                    int
	agentAddOpen                     bool
	agentAddName, agentAddCommand    string
	agentAddIcon                     string
	agentEditName                    string
	agentEditValueName               string
	agentEditCommand                 string
	agentRegistryOpen                bool
	agentSettingsTab                 string
	agentImportOpen                  bool
	agentImportName                  string
	agentImportAgentMenu             bool
	importConn                       *acpConn
	importRun                        int
	importStarting                   bool
	importLoading                    bool
	importErr                        string
	importCanList                    bool
	importSessions                   []acpSessionInfo
	importQuery                      string
	agentIcons                       map[string]*ui.SVG
	agentImages                      map[string]ui.ImageSource
	agentIconBusy                    map[string]bool
	messageKind                      string
	agentConfigQuery                 string
	agentPanelActive                 bool
	agentNewOpen                     bool
	agentIsolatedWorktree            bool
	chat                             *chatTab // Current conversation, or the initial draft before first use.
	chatTabs                         []*chatTab
	chatSeq                          int
	chatListQuery                    string
	vaelSessions                     []acpSessionInfo
	notifyAgent                      bool
	agentMentionKind                 byte
	agentTokenStart, agentTokenEnd   int
	agentMentionSelected             int
	agentCompletionQuery             string
	agentCompletionList              ui.ListState
	registry                         []acpRegistryAgent
	registryErr                      string
	registryLoading                  bool
	registryQuery                    string
	registryStatus                   map[string]string
	registryHas                      map[string]bool
	registryChecking                 bool
	registryRun                      int
	treeScroll                       ui.ScrollState
	branchFrom, branchName           string
	logPattern                       *regexp.Regexp
	logPatternKey                    string
	termMenuOpen                     bool
	envMenuOpen                      bool
	refreshing, gitBusy              bool
	generation                       int
	prompt                           *namePrompt
	chatRename                       *chatRenamePrompt
	pluginURL                        *pluginURLPrompt
	confirm                          *confirmation
	updater                          updater
}

func newApp() *app {
	ctx, cancel := context.WithCancel(context.Background())
	return &app{projectCtx: ctx, projectCancel: cancel, backend: core.NewLocal(), chats: workspace.Chats{}, notifyAgent: true, inlineBlame: true, blameLine: -1, pluginStates: workspace.PluginStates{}, pluginStorage: workspace.PluginStorage{}, activitySize: 28, lsps: map[string]*lspSession{}, debugBreaks: dapBreaks{}, debugBreakpointOptions: map[string]map[int]workspace.DebugBreakpoint{}, debugExceptionEnabled: map[string]bool{}, debugInlineValues: true, debugShare: 62, reading: map[string]uint64{}, sideWidth: defaultSideWidth, rightShare: defaultRightShare, logShare: 74, logBranchShare: 20, rightSection: "outline", bottomTab: "terminal", editorShare: defaultEditorShare, splitShare: 50, inlinePreviewShare: 50, stamps: map[string]workspace.Stamp{}, stale: map[string]string{}, commandUses: map[string]int{}, entries: map[string][]workspace.Entry{}, expanded: map[string]bool{}, loading: map[string]bool{}, themeID: "vael-dark", iconID: "badges", fontFamily: "monospace", minimap: true, sidebar: true, section: "files", guides: true, autoClose: true, numbers: true, selected: -1, termSelected: -1, registryStatus: map[string]string{}, registryHas: map[string]bool{}, agentIcons: map[string]*ui.SVG{}, agentImages: map[string]ui.ImageSource{}, agentIconBusy: map[string]bool{}, chat: &chatTab{state: chatState{caretPending: -1}}, logLocalOpen: true, logRemoteOpen: true, logRemoteClosed: map[string]bool{}, logGraphOn: true, logDetailOn: true}
}
func (a *app) active() *fileTab {
	if a.split && a.focusPane == 1 {
		if tab := a.paneTab(1); tab != nil {
			return tab
		}
	}
	return a.selectedTab()
}
func (a *app) dirty() bool {
	for _, f := range a.tabs {
		if f.state != nil && f.state.Buffer.Modified() {
			return true
		}
	}
	return false
}
func (a *app) report(err error) {
	if err != nil {
		a.message = err.Error()
		a.messageKind = "error"
	}
}

// toastKind is the kind of the notice a.message holds, for the toast
// that shows it.
func (a *app) toastKind() string {
	if a.messageKind != "" {
		return a.messageKind
	}
	text := a.message
	switch {
	case strings.HasPrefix(text, "已"), strings.Contains(text, "成功"),
		strings.HasPrefix(text, "替换了"), strings.HasPrefix(text, "重命名 "):
		return "success"
	case strings.HasPrefix(text, "失败"), strings.Contains(text, "失败："):
		return "error"
	}
	return "info"
}
func (a *app) requireProject() bool {
	if a.root == "" {
		a.message = "请先打开项目或连接工作环境。"
		return false
	}
	if a.disconnected {
		a.message = "核心连接已断开，请重新连接后重试。当前编辑内容仍保留在窗口中。"
		return false
	}
	return true
}
func (a *app) chooseProject() {
	a.chooseProjectInEnvironment(a.connection)
}

func (a *app) chooseProjectInEnvironment(connection *core.Connection) {
	if connection != nil {
		a.openRemoteProjectPicker()
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "打开项目", Directory: true})
		a.update(func() {
			a.report(err)
			if len(paths) == 0 {
				return
			}
			a.chooseProjectWindow(paths[0], nil)
		})
	}()
}
func (a *app) openProject(root string, discard ...bool) {
	a.openProjectInEnvironment(root, a.connection != nil, discard...)
}

func (a *app) openProjectLocal(root string, discard ...bool) {
	a.openProjectInEnvironment(root, false, discard...)
}

func (a *app) openProjectInEnvironment(root string, remote bool, discard ...bool) {
	if remote && a.connection != nil {
		connection := *a.connection
		connection.Root = root
		a.connectEnvironment(connection, discard...)
		return
	}
	if a.dirty() && len(discard) == 0 {
		a.confirm = &confirmation{"切换项目？", "切换项目将关闭所有文件并丢弃未保存的修改。", func() { a.openProjectInEnvironment(root, remote, true) }}
		return
	}
	version, ctx := a.beginConnection()
	edits := a.captureEdits()
	backend := core.NewLocal()
	go func() {
		info, err := backend.Stat(ctx, root)
		environment, _ := backend.Info(ctx)
		a.update(func() {
			if version != a.connectionVersion {
				_ = backend.Close()
				return
			}
			a.finishConnection()
			a.report(err)
			if err != nil {
				return
			}
			if !info.Directory {
				a.report(fmt.Errorf("请选择文件夹"))
				return
			}
			if a.newEditsSince(edits) {
				_ = backend.Close()
				a.confirm = &confirmation{"切换项目？", "打开过程中有新的编辑，继续切换将丢弃这些修改。", func() { a.openProjectInEnvironment(root, remote, true) }}
				return
			}
			a.useProject(backend, nil, info.Path)
			a.environmentInfo = environment
		})
	}()
}
func (a *app) useProject(backend *core.Client, connection *core.Connection, root string) {
	if a.debug != nil {
		a.debug.stop()
	}
	a.resetProjectRequests()
	// The language servers of the project before do not serve the files
	// of the one that opens; they are stopped while their core is still
	// the current one.
	a.stopLSP()
	// The core is reused when the project changes within the same
	// environment; only a core of another environment is closed.
	if a.backend != nil && a.backend != backend {
		_ = a.backend.Close()
	}
	// Imported lists are project-specific. Local probes accept cwd per call;
	// remote probes also have the launch environment and root baked in.
	a.stopImportAgent()
	a.agentImportOpen = false
	if a.connection != nil || connection != nil {
		a.stopAgentProbes()
	}
	a.backend, a.connection = backend, connection
	a.environmentInfo = core.Info{}
	a.dapToolInstalled = map[string]bool{}
	a.registryHas = map[string]bool{}
	a.registryChecking = true
	a.disconnected, a.connectionError = false, ""
	a.task, a.taskHistory, a.taskCommand, a.taskConfigName = task{}, nil, "", ""
	a.symbols, a.symbolQuery, a.workspaceSymbolQuery = nil, "", ""
	a.panelFocus = ""
	a.problemQuery, a.todoQuery, a.chatListQuery = "", "", ""
	a.httpResponse, a.httpStatus, a.httpError, a.httpRequestURL, a.httpDuration = "", "", "", "", 0
	a.forwardLocal, a.forwardRemote, a.forwardHost = "", "", ""
	a.debugLog, a.debugWatchInput, a.debugEvalInput = nil, "", ""
	a.debugConfigIndex, a.debugMenuOpen, a.debugBreakpointEditorOpen = 0, false, false
	a.termMenuOpen, a.branchMenuOpen = false, false
	a.gitError = ""
	a.index = workspace.FileIndex{}
	a.quickOpen, a.indexing, a.searching = false, false, false
	a.quickQuery, a.searchQuery, a.replaceWith = "", "", ""
	a.searchResults = workspace.SearchResults{}
	for _, t := range a.terms {
		t.term.Close()
	}
	a.generation++
	for _, tab := range a.tabs {
		a.stopVideo(tab)
		a.closeHTMLPreview(tab)
	}
	a.root, a.tabs, a.terms = root, nil, nil
	a.closedTabs = nil
	a.languagePickerOpen, a.languageQuery = false, ""
	a.closeAllForwards()
	a.detectedRunConfigs = nil
	a.loadDetectedRunConfigurations()
	a.splitPreviewPath = ""
	a.selected, a.termSelected, a.shellNumber = -1, -1, 0
	a.clearHistory()
	a.entries, a.expanded, a.loading = map[string][]workspace.Entry{}, map[string]bool{root: true}, map[string]bool{}
	a.forgetFileStamps()
	a.repo, a.refreshing, a.gitBusy = nil, false, false
	a.gitOperation = ""
	a.worktrees, a.worktreesLoading, a.worktreesError = nil, false, ""
	a.worktreeChanges = nil
	a.worktreeMenuOpen = false
	a.worktreePrompt = nil
	a.cancelReconnectTimer()
	a.branches, a.remoteBranches, a.commits, a.branchOpen = nil, nil, nil, false
	a.upstream, a.branchAhead, a.branchBehind, a.branchQuery = "", 0, 0, ""
	a.logShown, a.logShownKey, a.logDetailHash = nil, "", ""
	a.commitMore, a.commitQuery = false, ""
	a.commitAmend, a.commitPathFilter, a.commitPathIsDir = false, "", false
	a.stashes, a.stashOpen, a.stashLoading, a.stashQuery, a.stashPrompt = nil, false, false, "", nil
	a.comparePickPath = ""
	a.fileCompareOpen, a.fileCompareQuery = false, ""
	a.logComparePick = ""
	a.tagsOpen, a.tagsLoading, a.gitTags = false, false, nil
	a.remotesOpen, a.remotesLoading, a.gitRemotes = false, false, nil
	a.crumbOpenKey, a.crumbDirOverride = "", ""
	a.saveAsPrompt = nil
	if a.aiCommitCancel != nil {
		a.aiCommitCancel()
		a.aiCommitCancel = nil
	}
	a.aiCommitBusy = false
	a.resetInlineBlame()
	a.reviewComments, a.reviewDraft, a.editorReviewPrompt = nil, nil, nil
	if a.gh.cancel != nil {
		a.gh.cancel()
	}
	a.gh = ghState{}
	a.logCommits, a.logSelected, a.logDetail = nil, -1, nil
	a.logLoaded = false
	a.logQuery, a.logAuthor, a.logBranch = "", "", ""
	a.logSince, a.logPath, a.logPathInput = "", "", ""
	a.logBranchOpen, a.logAuthorOpen, a.logSinceOpen, a.logPathOpen = false, false, false, false
	a.logBranchQuery, a.logLocalOpen, a.logRemoteOpen = "", true, true
	a.logRemoteClosed = map[string]bool{}
	a.filter, a.message, a.commit = "", "", ""
	if a.win != nil {
		a.win.SetTitle(filepath.Base(root) + " — Vael")
	}
	a.loadDir(root)
	a.loadDAPConfigs()
	a.refreshDAPToolStates()
	a.refreshRegistryTools()
	a.refreshGit()
	a.loadWorktrees()
	a.refreshIndex()
	a.rememberEnvironment()
	a.applyPendingForwards()
	a.restoreForwards()
	a.watchBackend(backend)
	go a.watchFiles(a.projectCtx, backend)
	if a.pendingSession != nil {
		session := *a.pendingSession
		a.pendingSession = nil
		a.restoreFiles(session)
	}
	files := a.pendingLaunchFiles
	a.pendingLaunchFiles = nil
	for _, file := range files {
		a.openFileLine(file.path, file.line, file.col)
	}
	newFiles := a.pendingNewFiles
	a.pendingNewFiles = nil
	for _, name := range newFiles {
		a.createLaunchFile(name)
	}
	diffs := a.pendingLaunchDiffs
	a.pendingLaunchDiffs = nil
	for _, pair := range diffs {
		a.compareTwoFiles(pair[0], pair[1])
	}
}
func (a *app) loadDir(path string) {
	if a.root == "" || a.disconnected {
		return
	}
	if a.loading[path] {
		return
	}
	a.loading[path] = true
	generation := a.generation
	backend := a.backend
	ctx := a.projectCtx
	go func() {
		entries, err := backend.List(ctx, path)
		a.update(func() {
			if generation != a.generation {
				return
			}
			delete(a.loading, path)
			a.report(err)
			if err == nil {
				a.entries[path] = entries
			}
		})
	}()
}

// noteRecent puts path first in the files opened lately, keeping the list
// short, as an IDE's recent files.
func (a *app) noteRecent(path string) {
	i := slices.Index(a.recentFiles, path)
	if i < 0 {
		i = len(a.recentFiles)
		a.recentFiles = append(a.recentFiles, "")
	}
	copy(a.recentFiles[1:], a.recentFiles[:i])
	a.recentFiles[0] = path
	a.recentFiles = a.recentFiles[:min(20, len(a.recentFiles))]
}

func (a *app) openFile(path string) {
	a.openFileMode(path, false, nil)
}

// A single click in the tree opens a replaceable preview.
func (a *app) openPreview(path string) {
	a.openFileMode(path, true, nil)
}

func (a *app) openFileAt(path string, start, end int) {
	a.openFileMode(path, false, func(st *editor.State) { st.Select(start, end) })
}

// File links and command-line arguments use one-based lines and columns.
func (a *app) openFileLine(path string, line, column int) {
	if line <= 0 {
		a.openFile(path)
		return
	}
	a.openFileMode(path, false, func(st *editor.State) { st.GoTo(editor.Pos{Line: line - 1, Col: max(0, column-1)}) })
}

// Keep the destination with its read. Only the newest request for a path
// can install a buffer and its matching disk stamp.
func (a *app) openFileMode(path string, preview bool, jump func(*editor.State)) {
	a.openVersion++
	version, pane := a.openVersion, a.focusPane
	a.previewTarget = path
	var from location
	if !a.navGoing {
		from = a.currentLocation()
	}
	for i, f := range a.tabs {
		if f.path == path && f.diff == nil {
			if !preview {
				f.preview = false
			}
			a.focusTab(i)
			a.finishOpen(f, from, jump)
			return
		}
	}
	if !a.requireProject() {
		return
	}
	kind := previewKindOf(path)
	if kind != viewText {
		a.rememberNavigation(from, path)
	}
	switch kind {
	case viewImage:
		a.openPreviewBinary(path, preview, true)
		return
	case viewVideo:
		a.openPreviewVideo(path, preview)
		return
	case viewBytes:
		a.openPreviewBinary(path, preview, false)
		return
	}
	generation, backend, ctx := a.generation, a.backend, a.projectCtx
	origin := a.paneTab(pane)
	var revision uint64
	if origin != nil && origin.state != nil {
		revision = origin.state.Buffer.Version()
	}
	a.reading[path] = version
	go func() {
		text, stamp, err := backend.ReadFile(ctx, path)
		a.update(func() {
			if generation != a.generation || a.reading[path] != version {
				return
			}
			delete(a.reading, path)
			if ctx.Err() != nil {
				return
			}
			// Independent opens keep their tabs even if another one finished first.
			// A superseded preview must never replace the current tab.
			background := version != a.openVersion
			if origin != nil {
				background = background || origin != a.paneTab(pane) || origin.state != nil && origin.state.Buffer.Version() != revision
			}
			if preview && (background || pane != a.focusPane) {
				return
			}
			if err != nil {
				if isBinaryReadError(err) {
					a.rememberNavigation(from, path)
					a.openPreviewBinary(path, preview, false)
					return
				}
				a.report(err)
				return
			}
			// Session restore can install the same file while the read is in flight.
			// Keep its buffer and never apply disk offsets to newer edits.
			if restored := a.tabForPath(path); restored != nil {
				if background || pane != a.focusPane || restored.state == nil || restored.state.Buffer.Modified() || restored.original != text {
					return
				}
				a.focusTab(a.globalTabIndex(path))
				a.finishOpen(restored, from, jump)
				return
			}
			b := editor.NewBuffer(text)
			b.SetLanguage(a.languageForFile(path))
			font := a.editorFont()
			initialView := viewText
			if jsonlExt(path) {
				initialView = viewJSONL
			}
			tab := &fileTab{path: path, original: text, preview: preview, view: initialView,
				state: &editor.State{Buffer: b, KeepScrollbars: true, Font: font}}
			a.bindSourceActions(tab)
			if background || pane != a.focusPane {
				a.placeBackgroundTab(tab, pane, !background)
				if jump != nil {
					jump(tab.state)
				}
			} else {
				a.placeTab(tab, preview)
				a.finishOpen(tab, from, jump)
			}
			a.stamps[path] = stamp
			a.watchVersion++
			a.updateWatchTargets()
			a.refreshDiffBase(tab)
			a.lspDidOpen(tab)
			a.debugMarks(tab)
		})
	}()
}

// Restored tabs offer the same actions as newly opened files.
func (a *app) bindSourceActions(tab *fileTab) {
	tab.state.OnDefinition = func(offset int) { a.defineAt(tab, offset) }
	tab.state.ContextMenu = func(m *ui.Menu) {
		if m.Item("复制路径").Chosen() {
			mygo.Clipboard.WriteText(tab.path)
		}
		linkMenu(m, a, tab)
		if m.Item("在文件树中显示").Chosen() {
			a.revealInTree(tab.path)
			a.sidebar = true
			a.section = "files"
		}
		m.Separator()
		if m.Item("重命名…").Chosen() {
			a.renameTarget, a.renameValue = tab.path, filepath.Base(tab.path)
		}
		m.Separator()
		if m.Item("添加到对话").Chosen() {
			a.addSelectionToAgent(tab)
		}
		if m.Item("添加审查批注…").Chosen() {
			a.addEditorReviewComment()
		}
		if m.Item("与剪贴板比较").Chosen() {
			a.compareWithClipboard()
		}
		if a.repo != nil && m.Item("与分支或修订比较…").Chosen() {
			a.showCompareFileWithRef()
		}
		if a.repo != nil && m.Item("查看文件历史").Chosen() {
			a.openFileHistory(tab.path, false)
		}
		if scriptKind(tab) != "" && m.Item("在终端运行当前脚本").Chosen() {
			a.runScript(tab)
		}
		if isHTTPFile(tab.path) && m.Item("运行当前 HTTP 请求").Chosen() {
			a.runHTTPAtCursor()
		}
	}
}

func (a *app) finishOpen(tab *fileTab, from location, jump func(*editor.State)) {
	if jump != nil && tab.state != nil {
		if tab.view != viewText {
			a.showDocumentSource(tab, a.focusPane)
		}
		jump(tab.state)
		a.panelFocus = "editor"
	}
	a.rememberNavigation(from, tab.path)
	a.noteRecent(tab.path)
}

// placeTab puts a new tab in the editor, or in the place of the preview it
// replaces, and gives it the keyboard.
func (a *app) placeTab(tab *fileTab, preview bool) {
	if preview {
		if i := a.previewIndex(); i >= 0 {
			old := a.tabs[i]
			a.stopVideo(old)
			a.closeHTMLPreview(old)
			a.lspDidClose(old)
			delete(a.stamps, old.path)
			if a.lastActiveTab == old {
				a.lastActiveTab = tab
			}
			a.tabs[i] = tab
			for leftIndex, leftTab := range a.leftTabs {
				if leftTab == old {
					a.leftTabs[leftIndex] = tab
				}
			}
			for rightIndex, rightTab := range a.rightTabs {
				if rightTab == old {
					a.rightTabs[rightIndex] = tab
				}
			}
			if a.split && a.splitPath == old.path {
				a.splitPath = tab.path
			}
			a.focusTab(i)
			return
		}
	}
	a.tabs = append(a.tabs, tab)
	a.focusTab(len(a.tabs) - 1)
}

// previewIndex is the tab another preview replaces, in the pane that has
// the keyboard: the one that is a preview still, and holds no change of
// the user's. A preview that was edited is pinned where it is, so that
// its text is not lost.
func (a *app) previewIndex() int {
	right := a.split && a.focusPane == 1
	tabs := a.tabs
	if right {
		tabs = a.rightTabs
	} else if a.leftTabs != nil {
		tabs = a.leftTabs
	}
	for _, f := range tabs {
		if !f.preview || f.diff != nil || f.commitDiff != nil {
			continue
		}
		if f.state != nil && f.state.Buffer.Modified() {
			f.preview = false
			continue
		}
		return a.globalTabIndex(f.path)
	}
	return -1
}

// pinPreviews turns the previews whose text the user changed into tabs of
// their own, as an edit of a preview does in an IDE.
func (a *app) pinPreviews() {
	for _, f := range a.tabs {
		if f.preview && f.state != nil && f.state.Buffer.Modified() {
			f.preview = false
		}
	}
}
func (a *app) save() {
	if !a.requireProject() {
		if f := a.active(); f != nil && f.untitled {
			a.openSaveAs(f)
		}
		return
	}
	if f := a.active(); f != nil && f.diff != nil && f.diffSavePath != "" {
		a.saveDiffTab(f)
		return
	}
	a.saveTab(a.active())
}
func (a *app) closeTab(index int) {
	if index < 0 || index >= len(a.tabs) {
		return
	}
	f := a.tabs[index]
	close := func() {
		for i, tab := range a.tabs {
			if tab == f {
				if a.splitPreviewPath == f.path {
					a.splitPreviewPath = ""
				}
				a.stopVideo(f)
				a.closeHTMLPreview(f)
				if f.commitDiff != nil && f.commitDiff.cancel != nil {
					f.commitDiff.cancel()
				}
				a.recordClosedTab(f)
				a.tabs = append(a.tabs[:i], a.tabs[i+1:]...)
				a.selected = selectionAfterClose(a.selected, i, len(a.tabs))
				a.removePaneTabs(map[*fileTab]bool{f: true})
				delete(a.stamps, f.path)
				a.lspDidClose(f)
				a.updateWatchTargets()
				return
			}
		}
	}
	if f.state != nil && f.state.Buffer.Modified() {
		a.confirm = &confirmation{"关闭文件？", "“" + filepath.Base(f.path) + "”的修改尚未保存。", close}
	} else {
		close()
	}
}
func (a *app) refreshGit() {
	if a.refreshing || a.root == "" || a.disconnected {
		return
	}
	a.refreshing = true
	a.gitStatusRequest++
	request := a.gitStatusRequest
	operationRequest := a.gitOperationRequest
	root, generation := a.root, a.generation
	backend := a.backend
	ctx := a.projectCtx
	go func() {
		repo, err := backend.Status(ctx, root)
		a.update(func() {
			if generation != a.generation || request != a.gitStatusRequest {
				return
			}
			a.refreshing = false
			a.repo = repo
			a.gitError = ""
			// A Git action may already have probed the markers while status ran.
			if operationRequest == a.gitOperationRequest {
				a.refreshGitOperation()
			}
			if err != nil {
				a.gitError = err.Error()
			}
			for _, tab := range a.tabs {
				if d := tab.commitDiff; d != nil && d.working {
					a.refreshReview(d)
				}
			}
			// A file that was opened before the repository was known has
			// no base yet: it is given one.
			if a.repo != nil {
				for _, tab := range a.tabs {
					if tab.state != nil && tab.state.DiffBase == nil {
						a.refreshDiffBase(tab)
					}
				}
			}
		})
	}()
}
func (a *app) gitAction(fn func() error) {
	a.runGitAction(fn, a.invalidateGitHistory)
}

func (a *app) runGitAction(fn func() error, onSuccess func()) {
	if !a.requireProject() {
		return
	}
	if a.gitBusy {
		return
	}
	a.gitBusy = true
	generation := a.generation
	go func() {
		err := fn()
		a.update(func() {
			if generation != a.generation {
				return
			}
			a.gitBusy = false
			a.report(err)
			// Supersede a status read started before this index change.
			a.refreshing = false
			a.refreshGit()
			// A checkout or a worktree removal changes which branch each
			// worktree has, and the menus read that.
			a.refreshWorktrees()
			a.refreshGitOperation()
			if err == nil && onSuccess != nil {
				onSuccess()
			}
		})
	}()
}
func (a *app) openDiff(change workspace.Change, staged bool) {
	if !a.requireProject() {
		return
	}
	if a.repo == nil {
		return
	}
	root, generation := a.repo.Root, a.generation
	backend := a.backend
	workingPath := a.joinPath(root, change.Path)
	ctx := a.projectCtx
	go func() {
		oldPath := change.Path
		if change.Original != "" {
			oldPath = change.Original
		}
		var old, next string
		var err error
		if staged {
			if change.Code[0] != 'A' {
				old, err = backend.Git(ctx, root, "show", "HEAD:"+oldPath)
			}
			if err == nil && change.Code[0] != 'D' {
				next, err = backend.Git(ctx, root, "show", ":"+change.Path)
			}
		} else {
			if change.Code != "??" {
				old, err = backend.Git(ctx, root, "show", ":"+change.Path)
			}
			if err == nil && change.Code[1] != 'D' {
				next, err = backend.Read(ctx, workingPath)
			}
		}
		a.update(func() {
			if generation != a.generation {
				return
			}
			a.report(err)
			if err != nil {
				return
			}
			before, after := editor.NewBuffer(old), editor.NewBuffer(next)
			editable := !staged && change.Code[1] != 'D'
			if editable {
				if openTab := a.tabForPath(workingPath); openTab != nil && openTab.state != nil {
					after = openTab.state.Buffer
				}
			}
			before.SetLanguage(a.languageForFile(change.Path))
			if after.Language() == nil {
				after.SetLanguage(a.languageForFile(change.Path))
			}
			label := "工作区"
			if staged {
				label = "已暂存"
			}
			diff := &editor.DiffState{
				Old: before, New: after, Layout: a.diffLayout,
				ExpandUnchanged: a.diffExpandUnchanged,
				Editable:        editable && a.diffEditMode,
				HunkActions:     editable,
				KeepScrollbars:  true, Font: a.editorFont(), LineHeight: a.editorLineHeight(),
			}
			tab := &fileTab{path: change.Path + " · " + label, diff: diff, diffFile: change.Path}
			if editable {
				tab.diffSavePath = workingPath
				tab.diffOriginal = next
			}
			a.attachDiffReviewHooks(tab, change.Path, diff)
			a.tabs = append(a.tabs, tab)
			a.focusTab(len(a.tabs) - 1)
		})
	}()
}
func (a *app) collapseAllFolders() {
	if a.root == "" {
		return
	}
	a.expanded = map[string]bool{a.root: true}
}

func (a *app) create() {
	if !a.requireProject() {
		return
	}
	p := a.prompt
	if p == nil {
		return
	}
	baseDir := a.root
	if strings.TrimSpace(p.dir) != "" {
		baseDir = p.dir
	}
	root, generation := baseDir, a.generation
	name, directory := strings.TrimSpace(p.name), p.directory
	backend := a.backend
	ctx := a.projectCtx
	go func() {
		err := backend.Create(ctx, root, name, directory)
		a.update(func() {
			if generation != a.generation {
				return
			}
			a.report(err)
			if err == nil {
				a.prompt = nil
				a.expanded[root] = true
				a.loadDir(root)
				a.refreshIndex()
				if !directory {
					a.openFile(a.joinPath(root, name))
				}
			}
		})
	}()
}
