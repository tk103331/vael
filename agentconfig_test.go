package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"vael/internal/workspace"
)

// configOf finds a selector of the session by its ID.
func configOf(config []acpConfigOption, id string) *acpConfigOption {
	for i := range config {
		if config[i].ID == id {
			return &config[i]
		}
	}
	return nil
}

// startAgentHelper starts the fake agent the protocol tests answer with.
func startAgentHelper(t *testing.T) (*app, chan func()) {
	t.Helper()
	a, queue := testDispatchApp(t)
	a.root = t.TempDir()
	helper := "VAEL_ACP_AGENT=1 " + os.Args[0] + " -test.run=TestACPAgentHelper"
	if err := a.agents.Add(workspace.Agent{Name: "Helper", Command: helper}); err != nil {
		t.Fatal(err)
	}
	a.agentChosen = "Helper"
	a.startAgent()
	pumpUntil(t, queue, func() bool { return a.chat.state.status == "已连接" })
	return a, queue
}

func TestTheAgentSelectorsComeWithTheSession(t *testing.T) {
	a, queue := startAgentHelper(t)
	defer a.stopAgent()
	if len(a.chat.state.config) != 3 {
		t.Fatalf("the options: %+v", a.chat.state.config)
	}
	model := configOf(a.chat.state.config, "model")
	if model == nil || !model.IsModel() || model.CurrentName() != "Fast" {
		t.Fatalf("the model: %+v", model)
	}
	if mode := configOf(a.chat.state.config, "mode"); mode == nil || mode.Category != "mode" {
		t.Fatalf("the mode: %+v", mode)
	}
	thinking := configOf(a.chat.state.config, "thinking")
	if thinking == nil || !thinking.IsBoolean() || thinking.Bool() {
		t.Fatalf("the switch: %+v", thinking)
	}
	// A choice, and a switch, each ask the agent, whose answer holds the
	// whole list.
	a.setAgentConfig(*model, "smart")
	pumpUntil(t, queue, func() bool {
		current := configOf(a.chat.state.config, "model")
		return current != nil && current.CurrentName() == "Smart"
	})
	if got := configOf(a.chat.state.config, "model"); got.Value() != "smart" {
		t.Fatalf("the model is %+v", got)
	}
	a.setAgentConfig(*thinking, true)
	pumpUntil(t, queue, func() bool {
		current := configOf(a.chat.state.config, "thinking")
		return current != nil && current.Bool()
	})
}

func TestTheAgentModeChanges(t *testing.T) {
	a, queue := startAgentHelper(t)
	defer a.stopAgent()
	if a.chat.state.modeID != "ask" || len(a.chat.state.modes) != 2 {
		t.Fatalf("the modes: %q %+v", a.chat.state.modeID, a.chat.state.modes)
	}
	a.setAgentMode("code")
	pumpUntil(t, queue, func() bool { return a.chat.state.modeID == "code" })
	if a.agentModeName() != "Code" {
		t.Fatalf("the mode is %q", a.agentModeName())
	}
}

func TestTheAgentComposerSendsWithEnter(t *testing.T) {
	a, queue := testDispatchApp(t)
	a.root = t.TempDir()
	helper := "VAEL_ACP_AGENT=1 " + os.Args[0] + " -test.run=TestACPAgentHelper"
	if err := a.agents.Add(workspace.Agent{Name: "Helper", Command: helper}); err != nil {
		t.Fatal(err)
	}
	a.agentChosen = "Helper"
	a.rightPanel = true
	a.rightSection = "agent"
	a.startAgent()
	pumpUntil(t, queue, func() bool { return a.chat.state.status == "已连接" })
	defer a.stopAgent()

	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if _, ok := tt.Find("模型：Fast"); !ok {
		t.Fatalf("the model chip is not drawn: %v", tt.Texts())
	}
	if _, ok := tt.Find("模式：Ask"); !ok {
		t.Fatalf("the mode chip is not drawn: %v", tt.Texts())
	}
	if _, ok := tt.Find("思考：关"); !ok {
		t.Fatalf("the switch chip is not drawn: %v", tt.Texts())
	}
	if err := tt.Click("Agent 输入"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("嗨")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	pumpUntil(t, queue, func() bool { return !a.chat.state.busy && agentSays(a.chat.state.lines, "agent", "你好") })
	if !agentSays(a.chat.state.lines, "you", "嗨") {
		t.Fatalf("the prompt was not sent: %+v", a.chat.state.lines)
	}
	if strings.TrimSpace(a.chat.state.input) != "" {
		t.Fatalf("the composer kept %q", a.chat.state.input)
	}
}

func TestTheAgentModelChipChooses(t *testing.T) {
	a, queue := testDispatchApp(t)
	a.root = t.TempDir()
	helper := "VAEL_ACP_AGENT=1 " + os.Args[0] + " -test.run=TestACPAgentHelper"
	if err := a.agents.Add(workspace.Agent{Name: "Helper", Command: helper}); err != nil {
		t.Fatal(err)
	}
	a.agentChosen = "Helper"
	a.rightPanel = true
	a.rightSection = "agent"
	a.startAgent()
	pumpUntil(t, queue, func() bool { return a.chat.state.status == "已连接" })
	defer a.stopAgent()

	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if err := tt.Click("模型：Fast"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("选择 Smart"); !ok {
		t.Fatalf("the choices are not drawn: %v", tt.Texts())
	}
	if err := tt.Click("选择 Smart"); err != nil {
		t.Fatal(err)
	}
	pumpUntil(t, queue, func() bool { return configOf(a.chat.state.config, "model").CurrentName() == "Smart" })
	tt.Frame()
	if _, ok := tt.Find("模型：Smart"); !ok {
		t.Fatalf("the chip did not change: %v", tt.Texts())
	}
}

// TestTheModelChoicesOpenAboveTheChip covers the selectors by the box:
// their lists rise from the chip rather than covering the conversation.
func TestTheModelChoicesOpenAboveTheChip(t *testing.T) {
	a, _ := startAgentHelper(t)
	defer a.stopAgent()
	a.rightPanel, a.rightSection = true, "agent"
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	chip, ok := tt.Find("模型：Fast")
	if !ok {
		t.Fatalf("the chip is not drawn: %v", tt.Texts())
	}
	if err := tt.Click("模型：Fast"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	choice, ok := tt.Find("选择 Smart")
	if !ok {
		t.Fatalf("the choices are not drawn: %v", tt.Texts())
	}
	if choice.Y+choice.H > chip.Y {
		t.Fatalf("the choices open below the chip: choice %+v, chip %+v", choice, chip)
	}
}

// TestALongModelListFilters covers a selector with more than ten values:
// the list offers a filter, and keeps only the values that match it.
func TestALongModelListFilters(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	a.rightPanel, a.rightSection = true, "agent"
	a.ensureChats()
	choices := make([]acpConfigChoice, 0, 12)
	for i := 0; i < 12; i++ {
		name := "model-" + string(rune('a'+i))
		if i == 7 {
			name = "needle-model"
		}
		choices = append(choices, acpConfigChoice{Value: name, Name: name})
	}
	a.chat.state.config = []acpConfigOption{{
		ID: "model", Name: "Model", Type: "select",
		CurrentValue: json.RawMessage(`"model-a"`), Options: choices,
	}}
	a.chat.state.optionOpen = "model"
	a.agentConfigQuery = "needle"
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if _, ok := tt.Find("过滤选项"); !ok {
		t.Fatalf("the long list has no filter: %v", tt.Texts())
	}
	if _, ok := tt.Find("选择 needle-model"); !ok {
		t.Fatalf("the matching value is missing: %v", tt.Texts())
	}
	if _, ok := tt.Find("选择 model-b"); ok {
		t.Fatalf("a value that does not match is still there: %v", tt.Texts())
	}
}

// TestAnAgentThatRejectsMCPStartsWithoutIt covers the Agents that answer
// session/new with Invalid params when they are handed the editor's MCP
// server: the session is made again without it, and the conversation runs.
func TestAnAgentThatRejectsMCPStartsWithoutIt(t *testing.T) {
	a, queue := testDispatchApp(t)
	defer a.stopAgent()
	a.root = t.TempDir()
	helper := "VAEL_ACP_AGENT=1 VAEL_ACP_REJECT_MCP=1 " + os.Args[0] + " -test.run=TestACPAgentHelper"
	if err := a.agents.Add(workspace.Agent{Name: "Helper", Command: helper}); err != nil {
		t.Fatal(err)
	}
	a.agentChosen = "Helper"
	a.startAgent()
	pumpUntil(t, queue, func() bool { return a.chat.state.status == "已连接" })
	found := false
	for _, line := range a.chat.state.lines {
		if strings.Contains(line.Text, "不接受编辑器的 MCP 工具") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the fallback is not said: %+v", a.chat.state.lines)
	}
}

func TestAgentMissingSessionIDKeepsOutboxForRetry(t *testing.T) {
	a, queue := testDispatchApp(t)
	a.root = t.TempDir()
	helper := "VAEL_ACP_AGENT=1 " + os.Args[0] + " -test.run=TestACPAgentHelper"
	if err := a.agents.Add(workspace.Agent{Name: "Helper", Command: helper, Env: map[string]string{"VAEL_ACP_NO_ID": "1"}}); err != nil {
		t.Fatal(err)
	}
	a.agentChosen = "Helper"
	a.sendAgentText("排队的消息")
	tab := a.chatActive()
	pumpUntil(t, queue, func() bool { return !tab.rt.starting })
	if !tab.rt.failed || tab.rt.conn != nil || len(tab.outbox) != 1 || len(a.chats) != 0 {
		t.Fatalf("invalid session accepted: %q, queued=%d", tab.state.status, len(tab.outbox))
	}
	a.ensureAgentStarted()
	if tab.rt.starting {
		t.Fatal("opening the panel retried a failed session")
	}
	a.agentByName("Helper").Env = nil
	a.startAgent()
	pumpUntil(t, queue, func() bool { return agentSays(tab.state.lines, "you", "排队的消息") })
	if tab.state.session != "s1" || len(tab.outbox) != 0 {
		t.Fatal("explicit retry lost the original message")
	}
}

// TestAFailedStartIsNotRetriedByChoosingTheTab covers a start that keeps
// failing: opening the conversation again shows the error it has instead
// of starting another ACP instance.
func TestAFailedStartIsNotRetriedByChoosingTheTab(t *testing.T) {
	a, queue := testDispatchApp(t)
	defer a.stopAgent()
	a.root = t.TempDir()
	helper := "VAEL_ACP_AGENT=1 VAEL_ACP_FAIL_NEW=1 " + os.Args[0] + " -test.run=TestACPAgentHelper"
	if err := a.agents.Add(workspace.Agent{Name: "Helper", Command: helper}); err != nil {
		t.Fatal(err)
	}
	a.agentChosen = "Helper"
	a.startAgent()
	pumpUntil(t, queue, func() bool { return a.chat.state.status == "连接失败" && !a.chat.rt.starting })
	starts := 0
	for _, line := range a.chat.state.lines {
		if strings.HasPrefix(line.Text, "启动 Helper") {
			starts++
		}
	}
	a.ensureAgentStarted()
	if a.chat.rt.starting || a.chat.rt.conn != nil {
		t.Fatal("choosing the tab started the failed Agent again")
	}
	after := 0
	for _, line := range a.chat.state.lines {
		if strings.HasPrefix(line.Text, "启动 Helper") {
			after++
		}
	}
	if after != starts {
		t.Fatalf("the failed start ran again: %d, not %d", after, starts)
	}
}

// TestAnAgentThatRejectsTheTypeFieldChangesItsModel covers the Agents
// such as Oni3 that validate set_config_option strictly: the request has
// only the session, the option and its value, with no extra type field.
func TestAnAgentThatRejectsTheTypeFieldChangesItsModel(t *testing.T) {
	a, queue := testDispatchApp(t)
	defer a.stopAgent()
	a.root = t.TempDir()
	helper := "VAEL_ACP_AGENT=1 VAEL_ACP_STRICT_CONFIG=1 " + os.Args[0] + " -test.run=TestACPAgentHelper"
	if err := a.agents.Add(workspace.Agent{Name: "Helper", Command: helper}); err != nil {
		t.Fatal(err)
	}
	a.agentChosen = "Helper"
	a.startAgent()
	pumpUntil(t, queue, func() bool { return a.chat.state.status == "已连接" })
	model := configOf(a.chat.state.config, "model")
	if model == nil {
		t.Fatalf("the model selector is missing: %+v", a.chat.state.config)
	}
	a.setAgentConfig(*model, "smart")
	pumpUntil(t, queue, func() bool {
		current := configOf(a.chat.state.config, "model")
		return current != nil && current.CurrentName() == "Smart"
	})
}

// TestTheAgentSettingsShowTheProbedVersionAndChoices covers the settings
// after the startup probe: the CLI version, and the choices a new session
// of that Agent offers.
func TestTheAgentSettingsShowTheProbedVersionAndChoices(t *testing.T) {
	a, queue := testDispatchApp(t)
	defer a.shutdown()
	a.root = t.TempDir()
	helper := "VAEL_ACP_AGENT=1 " + os.Args[0] + " -test.run=TestACPAgentHelper"
	if err := a.agents.Add(workspace.Agent{Name: "Helper", Command: helper}); err != nil {
		t.Fatal(err)
	}
	a.agents.Default = "Helper"
	a.agentSettingsSelected = "Helper"
	a.settingsOpen, a.settingsSection = true, settingsAgent
	a.probeAgent("Helper")
	pumpUntil(t, queue, func() bool {
		probe := a.agentProbes["Helper"]
		return probe != nil && !probe.loading && probe.version == "1" && len(probe.config) > 0
	})
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	for _, text := range []string{"CLI 版本", "1", "新任务", "模型"} {
		if _, ok := tt.Find(text); !ok {
			t.Fatalf("%q is missing from the Agent settings: %v", text, tt.Texts())
		}
	}
	if err := tt.Click("默认 模型：默认"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("默认值 Smart"); err != nil {
		t.Fatal(err)
	}
	if got := a.agentByName("Helper").Defaults["model"]; got != "smart" {
		t.Fatalf("the default model was not saved: %v", got)
	}
}

// TestANewSessionStartsWithTheAgentDefaults covers the default model the
// settings keep: the new session is moved to it as it starts.
func TestANewSessionStartsWithTheAgentDefaults(t *testing.T) {
	a, queue := startAgentHelper(t)
	defer a.stopAgent()
	agent := a.agentByName("Helper")
	if agent == nil {
		t.Fatal("the Helper agent is missing")
	}
	a.stopAgent()
	agent.Defaults = map[string]any{"model": "smart"}
	a.startAgent()
	pumpUntil(t, queue, func() bool {
		model := configOf(a.chat.state.config, "model")
		return a.chat.state.status == "已连接" && model != nil && model.CurrentName() == "Smart"
	})
}

func TestTheAgentPanelDrawsThoughtsToolsAndCode(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	a.rightPanel = true
	a.rightSection = "agent"
	a.ensureChats()
	a.chatActive().draft = false
	a.chat.state.lines = []agentLine{
		{Kind: "thought", Text: "先看看文件。\n再决定怎么改。", Collapsed: true},
		{Kind: "tool", Text: "读取 main.go", ToolKind: "read", State: "completed", Detail: "main.go: 3 行"},
		{Kind: "agent", Text: "改好了：\n```go\nfunc main() {}\n```\n可以跑一下。"},
	}
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if _, ok := tt.Find("读取 main.go"); !ok {
		t.Fatalf("the tool is not drawn: %v", tt.Texts())
	}
	if _, ok := tt.Find("func main() {}"); !ok {
		t.Fatalf("the code block is not drawn: %v", tt.Texts())
	}
	if _, ok := tt.Find("main.go: 3 行"); !ok {
		t.Fatalf("the tool's detail is not drawn: %v", tt.Texts())
	}
	// A thought that is done is folded; its header opens it.
	if _, ok := tt.Find("先看看文件。\n再决定怎么改。"); ok {
		t.Fatalf("the thought is open before it is clicked: %v", tt.Texts())
	}
	if err := tt.Click("思考过程"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if a.chat.state.lines[0].Collapsed {
		t.Fatal("the thought remained collapsed")
	}
	if _, ok := tt.Find("先看看文件。 再决定怎么改。"); !ok {
		t.Fatalf("the thought did not open: %v", tt.Texts())
	}
	// The tool's detail folds too.
	if err := tt.Click("读取 main.go"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("main.go: 3 行"); ok {
		t.Fatalf("the tool's detail did not fold: %v", tt.Texts())
	}
}

func TestThePermissionShowsWhatItAsks(t *testing.T) {
	var ask acpPermission
	ask.ToolCall.ToolCallID = "t2"
	ask.ToolCall.Title = "运行 go test"
	ask.ToolCall.Kind = "execute"
	ask.ToolCall.RawInput = json.RawMessage(`{"command":"go test ./..."}`)
	ask.Options = []acpPermissionOption{
		{OptionID: "once", Name: "允许一次", Kind: "allow_once"},
		{OptionID: "always", Name: "总是允许", Kind: "allow_always"},
		{OptionID: "no", Name: "拒绝", Kind: "reject_once"},
	}
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	a.rightPanel = true
	a.rightSection = "agent"
	a.ensureChats()
	a.chatActive().draft = false
	a.chat.state.pending = []acpPending{{id: 7, ask: ask}}
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	for _, text := range []string{"Agent 请求允许：运行 go test", "go test ./...", "允许一次", "总是允许", "拒绝"} {
		if _, ok := tt.Find(text); !ok {
			t.Fatalf("%q is not drawn: %v", text, tt.Texts())
		}
	}
	if err := tt.Click("拒绝"); err != nil {
		t.Fatal(err)
	}
	if len(a.chat.state.pending) != 0 {
		t.Fatalf("the request still waits: %+v", a.chat.state.pending)
	}
	if !agentSays(a.chat.state.lines, "note", "已拒绝：运行 go test") {
		t.Fatalf("lines: %+v", a.chat.state.lines)
	}
}

func TestAPermissionCommandIsRead(t *testing.T) {
	if got := permissionCommand(json.RawMessage(`{"command":"go test ./..."}`)); got != "go test ./..." {
		t.Fatalf("the command: %q", got)
	}
	if got := permissionCommand(json.RawMessage(`"rm -rf build"`)); got != "rm -rf build" {
		t.Fatalf("the words: %q", got)
	}
	if got := permissionCommand(nil); got != "" {
		t.Fatalf("nothing: %q", got)
	}
}

func TestTheAgentMarkdownIsSplit(t *testing.T) {
	blocks := splitAgentText("先说：\n```go\nfunc main() {}\n```\n再说。")
	if len(blocks) != 3 || blocks[1].code != true || blocks[1].lang != "go" ||
		blocks[1].text != "func main() {}" {
		t.Fatalf("the blocks: %+v", blocks)
	}
	spans := agentSpans("用 `go test` 或**直接跑**", 11.5, ui.Hex("#ffffff"), palette{})
	foundCode, foundBold := false, false
	for _, span := range spans {
		if span.Text == "go test" && span.Font == "monospace" {
			foundCode = true
		}
		if span.Text == "直接跑" && span.Weight == 650 {
			foundBold = true
		}
	}
	if !foundCode || !foundBold {
		t.Fatalf("the spans: %+v", spans)
	}
}

// TestTheAgentConfigBarPutsTheModelFirstAndShowsThinkingOnce checks the
// row of selectors: the model first, the thinking option named once, and
// no mode chip beside it when the agent offers config options.
func TestTheAgentConfigBarPutsTheModelFirstAndShowsThinkingOnce(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	a.rightPanel = true
	a.rightSection = "agent"
	a.chat.state.config = []acpConfigOption{
		{ID: "mode", Name: "模式", Category: "mode", Type: "select",
			CurrentValue: json.RawMessage(`"code"`),
			Options:      []acpConfigChoice{{Value: "ask", Name: "Ask"}, {Value: "code", Name: "Code"}}},
		{ID: "thinking", Name: "Thinking", Category: "thought_level", Type: "select",
			CurrentValue: json.RawMessage(`"medium"`),
			Options:      []acpConfigChoice{{Value: "low", Name: "Thinking: low"}, {Value: "medium", Name: "Thinking: medium"}}},
		{ID: "model", Name: "Model", Category: "model", Type: "select",
			CurrentValue: json.RawMessage(`"gpt"`),
			Options:      []acpConfigChoice{{Value: "gpt", Name: "magpie/GPT-6.1-Sol"}}},
	}
	// An agent that names its modes too, as the one of the report did.
	a.chat.state.modes = []acpMode{{ID: "m", Name: "Thinking: medium"}}
	a.chat.state.modeID = "m"
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	texts := strings.Join(tt.Texts(), "\n")
	model := strings.Index(texts, "Model：magpie/GPT-6.1-Sol")
	thinking := strings.Index(texts, "Thinking: medium")
	configMode := strings.Index(texts, "模式：Code")
	if model < 0 || thinking < 0 || configMode < 0 {
		t.Fatalf("the chips are not drawn: %v", tt.Texts())
	}
	if model > configMode || model > thinking {
		t.Fatalf("the model is not first: model %d, mode %d, thinking %d", model, configMode, thinking)
	}
	if strings.Contains(texts, "Thinking：Thinking: medium") {
		t.Fatalf("the thought option names its value twice: %v", tt.Texts())
	}
	if strings.Contains(texts, "模式：Thinking: medium") {
		t.Fatalf("the mode chip doubles the thought option: %v", tt.Texts())
	}
}

func TestTheAgentConfigOrderKeepsTheRest(t *testing.T) {
	options := []acpConfigOption{
		{ID: "mode"},
		{ID: "thinking", Category: "thought_level"},
		{ID: "model", Category: "model"},
		{ID: "context", Category: "model_config"},
	}
	ordered := agentConfigOrder(options)
	got := []string{ordered[0].ID, ordered[1].ID, ordered[2].ID, ordered[3].ID}
	want := []string{"model", "mode", "thinking", "context"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("the order: %v, not %v", got, want)
		}
	}
}

func TestALegacyModeIsShownWithoutConfigOptions(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	a.rightPanel = true
	a.rightSection = "agent"
	a.chat.state.modes = []acpMode{{ID: "ask", Name: "Ask"}, {ID: "code", Name: "Code"}}
	a.chat.state.modeID = "code"
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if _, ok := tt.Find("模式：Code"); !ok {
		t.Fatalf("the mode chip is not drawn: %v", tt.Texts())
	}
}

func TestAnUnknownConfigTypeIsLeftAlone(t *testing.T) {
	shown := agentConfigShown(acpConfigOption{ID: "x", Type: ""})
	if !shown {
		t.Fatal("a select of no type is hidden")
	}
	if !agentConfigShown(acpConfigOption{ID: "x", Type: "boolean"}) {
		t.Fatal("a switch is hidden")
	}
	if agentConfigShown(acpConfigOption{ID: "x", Type: "_custom"}) {
		t.Fatal("an unknown type is shown")
	}
	if agentConfigShown(acpConfigOption{}) {
		t.Fatal("an option without an ID is shown")
	}
}

// TestTheAgentContentIsAllHis checks that one Agent mark heads the
// thought, tools and answer of a turn, instead of naming each of them.
func TestTheAgentContentIsAllHis(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	a.rightPanel = true
	a.rightSection = "agent"
	a.chat.state.lines = []agentLine{
		{Kind: "you", Text: "嗨"},
		{Kind: "thought", Text: "写点什么。", Collapsed: true},
		{Kind: "tool", Text: "读取 main.go", ToolKind: "read", State: "completed", Detail: "main.go"},
		{Kind: "agent", Text: "你好。"},
		{Kind: "you", Text: "再来一次"},
		{Kind: "agent", Text: "好的。"},
	}
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	agents := 0
	for _, text := range tt.Texts() {
		if text == "Agent" {
			agents++
		}
	}
	// The panel's title is one more "Agent" than the two marks.
	if agents != 3 {
		t.Fatalf("the Agent marks: %d, %v", agents, tt.Texts())
	}
	for _, text := range tt.Texts() {
		if text == "· 思考" || text == "· 工具" {
			t.Fatalf("a mark names its kind again: %v", tt.Texts())
		}
	}
	if _, ok := tt.Find("你"); !ok {
		t.Fatalf("the user is not named: %v", tt.Texts())
	}
}

// TestAConversationStartsItsOwnAgentWhenThePanelChoosesAnother covers a
// conversation whose agent stopped: reopening it runs the agent it
// belongs to, never the one the panel happens to name last.
func TestAConversationStartsItsOwnAgentWhenThePanelChoosesAnother(t *testing.T) {
	a, queue := testDispatchApp(t)
	defer a.stopAgent()
	a.root = t.TempDir()
	helper := "VAEL_ACP_AGENT=1 " + os.Args[0] + " -test.run=TestACPAgentHelper"
	if err := a.agents.Add(workspace.Agent{Name: "Helper", Command: helper}); err != nil {
		t.Fatal(err)
	}
	if err := a.agents.Add(workspace.Agent{Name: "Other", Command: helper}); err != nil {
		t.Fatal(err)
	}
	a.agentChosen = "Helper"
	a.ensureChats()
	tab := a.chatActive()
	tab.agent = "Helper"
	a.startAgent()
	pumpUntil(t, queue, func() bool { return a.chat.state.status == "已连接" })
	a.stopAgent()
	a.agentChosen = "Other"
	a.sendAgentText("继续")
	pumpUntil(t, queue, func() bool { return a.chat.state.status == "已连接" })
	if a.chat.rt.activeName != "Helper" || a.agentChosen != "Helper" {
		t.Fatalf("the conversation ran %q, the panel's choice %q", a.chat.rt.activeName, a.agentChosen)
	}
	for _, line := range a.chat.state.lines {
		if strings.Contains(line.Text, "启动 Other") {
			t.Fatalf("the panel's agent started in the conversation: %+v", a.chat.state.lines)
		}
	}
}

// TestEachConversationRunsItsOwnAgent covers the independence of the
// tabs: opening another conversation starts a second ACP instance and
// leaves the first one running.
func TestEachConversationRunsItsOwnAgent(t *testing.T) {
	a, queue := startAgentHelper(t)
	defer a.shutdown()
	first := a.chatActive()
	if first.rt.conn == nil {
		t.Fatal("the first conversation has no agent")
	}
	a.chatNew()
	pumpUntil(t, queue, func() bool { return a.chat.state.status == "已连接" })
	second := a.chatActive()
	if second == first || second.rt.conn == nil {
		t.Fatal("the second conversation did not start its own agent")
	}
	if second.rt.conn == first.rt.conn {
		t.Fatal("the two conversations share one ACP instance")
	}
	a.chatSelect(a.chatIndexOf(first))
	if a.chat.rt.conn != first.rt.conn || a.chat.state.status != "已连接" {
		t.Fatal("choosing the first conversation did not keep its agent")
	}
	if first.rt.conn == nil || second.rt.conn == nil {
		t.Fatal("one of the agents stopped when the other was chosen")
	}
}

// TestANewConversationKeepsTheComposerUntilTheUserWrites covers the start
// of a conversation: whatever the agent says while it starts stays out of
// the middle, and the first message brings the stream.
func TestANewConversationKeepsTheComposerUntilTheUserWrites(t *testing.T) {
	a, queue := startAgentHelper(t)
	defer a.stopAgent()
	a.rightPanel, a.rightSection = true, "agent"
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if _, ok := tt.Find("开始新对话"); !ok {
		t.Fatalf("the composer is not in the middle: %v", tt.Texts())
	}
	for _, text := range tt.Texts() {
		if strings.Contains(text, "已就绪。") {
			t.Fatalf("the startup notes show before the user writes: %v", tt.Texts())
		}
	}
	if err := tt.Click("Agent 输入"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("你好")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	pumpUntil(t, queue, func() bool { return !a.chat.state.busy && agentSays(a.chat.state.lines, "agent", "你好") })
	tt.Frame()
	if _, ok := tt.Find("开始新对话"); ok {
		t.Fatalf("the stream did not take the place of the composer: %v", tt.Texts())
	}
}

// TestWritingWhileTheAgentStartsIsSentWhenItIsReady covers a message sent
// before the session exists: it waits, rather than getting lost or asking
// the user to start the agent first.
func TestWritingWhileTheAgentStartsIsSentWhenItIsReady(t *testing.T) {
	a, queue := testDispatchApp(t)
	defer a.stopAgent()
	a.root = t.TempDir()
	helper := "VAEL_ACP_AGENT=1 " + os.Args[0] + " -test.run=TestACPAgentHelper"
	if err := a.agents.Add(workspace.Agent{Name: "Helper", Command: helper}); err != nil {
		t.Fatal(err)
	}
	a.agentChosen = "Helper"
	a.ensureChats()
	a.chat.state.input = "启动时写下的话"
	a.sendToAgent()
	if len(a.chatActive().outbox) != 1 || strings.TrimSpace(a.chat.state.input) != "" {
		t.Fatalf("the message did not wait for the session: %+v %q", a.chatActive().outbox, a.chat.state.input)
	}
	pumpUntil(t, queue, func() bool { return agentSays(a.chat.state.lines, "you", "启动时写下的话") })
	if len(a.chatActive().outbox) != 0 {
		t.Fatalf("the message stayed in the outbox: %+v", a.chatActive().outbox)
	}
}

// TestOpeningASessionStartsItsAgent covers choosing a conversation: its
// agent runs without the user pressing a start button.
func TestOpeningASessionStartsItsAgent(t *testing.T) {
	a, queue := testDispatchApp(t)
	defer a.stopAgent()
	a.root = t.TempDir()
	helper := "VAEL_ACP_AGENT=1 " + os.Args[0] + " -test.run=TestACPAgentHelper"
	if err := a.agents.Add(workspace.Agent{Name: "Helper", Command: helper}); err != nil {
		t.Fatal(err)
	}
	a.agentChosen = "Helper"
	tab := &chatTab{id: "chat-open", title: "打开即启动", agent: "Helper",
		draft: true, state: blankChatState()}
	a.chatTabs, a.chat = []*chatTab{tab}, tab
	a.openChatTab(tab)
	pumpUntil(t, queue, func() bool { return a.chat.state.status == "已连接" })
	if a.chat.rt.conn == nil {
		t.Fatal("opening the session did not start its agent")
	}
}
