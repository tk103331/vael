package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"vael/internal/workspace"
)

func TestTheSettingsKeepOneHeight(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	a.loadLSPSettings()
	a.settingsOpen = true
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	done, ok := tt.Find("完成")
	if !ok {
		t.Fatal("the settings are not drawn")
	}
	for _, section := range []string{settingsEditor, settingsEnv, settingsLSP, settingsAgent} {
		a.settingsSection = section
		tt.Frame()
		other, ok := tt.Find("完成")
		if !ok {
			t.Fatalf("%q is not drawn", section)
		}
		if other.Y != done.Y {
			t.Fatalf("%q moved the window: %v, not %v", section, other.Y, done.Y)
		}
	}
}

func TestTheSettingsCanBeSearchedAndReset(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.settingsOpen = true
	a.settingsSection = settingsEditor
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if !tt.HasText("自动换行") || !tt.HasText("缩略图") {
		t.Fatalf("the settings are not drawn: %v", tt.Texts())
	}
	a.settingsQuery = "缩略图"
	tt.Frame()
	if !tt.HasText("缩略图") || tt.HasText("自动换行") {
		t.Fatalf("the search did not filter: %v", tt.Texts())
	}
	if !tt.HasText("编辑器") {
		t.Fatalf("the section of the setting went away: %v", tt.Texts())
	}
	a.settingsQuery = "没有这种设置"
	tt.Frame()
	if !tt.HasText("没有匹配的设置") {
		t.Fatalf("nothing says there is no match: %v", tt.Texts())
	}
	// Reset puts the section back the way it was.
	a.settingsQuery = ""
	a.wrap, a.minimap = true, false
	a.settingsSection = settingsEditor
	a.resetSettingsSection(settingsEditor)
	if a.wrap || !a.minimap || a.tabSize != 0 {
		t.Fatalf("the editor was not reset: wrap=%v mini=%v tabs=%d", a.wrap, a.minimap, a.tabSize)
	}
	a.settingsSection = settingsLook
	tt.Frame()
	if !tt.HasText("恢复默认") || !tt.HasText("打开配置目录") {
		t.Fatalf("the settings actions are not drawn: %v", tt.Texts())
	}
	// The about page says what Vael does with the user's work.
	a.settingsSection = settingsAbout
	tt.Frame()
	if !tt.HasText("没有遥测") {
		t.Fatalf("the about page: %v", tt.Texts())
	}
}

func TestSettingsSearchAcrossSections(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.settingsOpen, a.settingsSection = true, settingsLook
	a.agents.Items = []workspace.Agent{{Name: "unused", Command: "unused"}}
	tt := ui.NewTester(a.view, 800, 560)
	click := func(label string) {
		t.Helper()
		tt.Frame()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("搜索设置")
	tt.Type("保")
	tt.Frame()
	tt.Type("存")
	tt.Frame()
	if !tt.HasText("自动保存") || tt.HasText("图标栏大小") {
		t.Fatalf("search for %q: %v", a.settingsQuery, tt.Texts())
	}
	click("保存时格式化开关")
	if !a.formatOnSave || a.settingsSection != settingsLook {
		t.Fatal("search did not edit the preference in place")
	}
	click("清空搜索")
	if a.settingsQuery != "" || !tt.HasText("图标栏大小") {
		t.Fatal("clearing search did not restore appearance")
	}
	a.settingsQuery = "通知"
	before := a.notifyAgent
	click("Agent 完成时通知开关")
	if a.notifyAgent == before || len(a.agentProbes) > 0 || a.registryLoading {
		t.Fatal("search should only change the notification preference")
	}
	a.settingsQuery = " ssh "
	click("前往环境")
	if a.settingsSection != settingsEnv || a.settingsQuery != "" {
		t.Fatal("search did not navigate to environments")
	}
	a.settingsQuery = "没有这种设置"
	click("清除搜索条件")
	if a.settingsQuery != "" || a.settingsSection != settingsEnv {
		t.Fatal("clearing empty results did not restore environments")
	}
	a.settingsQuery = "保存"
	a.loadLSPSettings()
	a.lspSet.Languages["go"] = lspSetting{Enabled: true}
	a.lspOn["go"] = false
	click("完成")
	if a.lspSet.Languages["go"].Enabled {
		t.Fatal("closing settings did not apply LSP changes")
	}
	if a.settingsOpen || a.settingsQuery != "" {
		t.Fatal("closing settings did not clear search")
	}
}

func TestSettingsFitSmallWindows(t *testing.T) {
	for _, size := range [][2]int{{640, 480}, {800, 560}} {
		a, _ := testDispatchApp(t)
		a.settingsOpen = true
		tt := ui.NewTester(a.view, size[0], size[1])
		for _, page := range []struct{ section, control string }{
			{settingsLook, "选择主题：" + a.themeName()},
			{settingsEditor, "Tab 宽度：8"},
			{settingsAgent, "从 ACP Registry 添加…"},
		} {
			a.settingsSection = page.section
			tt.Frame()
			for _, label := range []string{"搜索设置", page.control, "完成"} {
				r, ok := tt.Find(label)
				if !ok || r.W <= 0 || r.H <= 0 || r.X < 0 || r.Y < 0 || r.X+r.W > float32(size[0]) || r.Y+r.H > float32(size[1]) {
					t.Errorf("%v %s: %q outside window: %+v", size, page.section, label, r)
				}
			}
		}
	}
}

func TestSettingsPluginListsScrollIndependently(t *testing.T) {
	for _, tab := range []string{"market", "installed"} {
		t.Run(tab, func(t *testing.T) {
			a, _ := testDispatchApp(t)
			a.settingsOpen, a.settingsSection, a.pluginSettingsTab = true, settingsPlugin, tab
			for i := range 24 {
				name := "Test Plugin " + itoa(i)
				a.pluginStore.Plugins = append(a.pluginStore.Plugins, workspace.PluginStoreEntry{ID: name})
				a.plugins = append(a.plugins, &plugin{manifest: workspace.PluginManifest{Name: name}})
			}
			tt := ui.NewTester(a.view, 800, 560)
			tt.Frame()
			fixed := "搜索插件"
			if tab == "installed" {
				fixed = "打开插件目录"
			}
			control, ok := tt.Find(fixed)
			first, found := tt.Find("Test Plugin 0")
			if !ok || !found || first.H == 0 {
				t.Fatalf("missing toolbar or first plugin: %v", tt.Texts())
			}
			tt.Scroll(first.X+5, first.Y+5, 0, 2000)
			tt.Frame()
			if after, ok := tt.Find(fixed); !ok || after != control {
				t.Errorf("%s moved with the list: %+v -> %+v", fixed, control, after)
			}
			if last, ok := tt.Find("Test Plugin 23"); !ok || last.H <= 0 || last.Y <= control.Y || last.Y+last.H > 560 {
				t.Errorf("last plugin not visible: %+v", last)
			}
		})
	}
}

func TestSettingsMarketScrollToTextSVG(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.settingsOpen, a.settingsSection, a.agentRegistryOpen = true, settingsAgent, true
	for i := range 48 {
		name := "Tool " + itoa(i)
		a.registry = append(a.registry, acpRegistryAgent{ID: name, Name: name})
	}
	// Drawing text through MyGo's monochrome icon mask deadlocks on the font lock.
	a.registry[47].Icon = "text.svg"
	a.agentIcons["text.svg"] = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><text x="2" y="12">A</text></svg>`))
	tt := ui.NewTester(a.view, 640, 480)
	tt.Frame()
	first, ok := tt.Find("Tool 0")
	if !ok || first.H == 0 {
		t.Fatal("missing first agent")
	}
	for range 20 {
		tt.Scroll(first.X+10, first.Y+10, 0, 120)
	}
	tt.Frame()
	last, ok := tt.Find("Tool 47")
	done, visible := tt.Find("完成")
	if !ok || !visible || last.H == 0 || last.Y+last.H >= done.Y {
		t.Fatalf("last agent %+v overlaps footer %+v", last, done)
	}
	if err := tt.Click("Tool 47"); err != nil || a.registryStatus["Tool 47"] == "" {
		t.Fatalf("last row did not respond: %v", err)
	}
	a.registryQuery = "Tool 0"
	tt.Frame()
	if row, ok := tt.Find("Tool 0"); !ok || row.H == 0 {
		t.Fatal("filtered list stayed scrolled past the result")
	}
}

func TestTheActivityBarSizeIsOfferedAndKept(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.settingsOpen = true
	a.settingsSection = settingsLook
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if !tt.HasText("图标栏大小") || !tt.HasText("大") {
		t.Fatalf("the setting is not offered: %v", tt.Texts())
	}
	a.activitySize = 32
	saved := a.snapshot()
	if saved.ActivitySize != 32 {
		t.Fatalf("the session: %+v", saved)
	}
	opened := newApp()
	defer opened.shutdown()
	opened.applyLayout(saved)
	if opened.activitySize != 32 {
		t.Fatalf("the size after reopening: %d", opened.activitySize)
	}
}

func TestTheSettingsScrollWhatIsTooLong(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	a.lspPath = ""
	a.loadLSPSettings()
	// Enough agents that the list of them is longer than the window.
	for i := 0; i < 16; i++ {
		name := "Agent " + strings.Repeat("长", 3) + itoa(i)
		if err := a.agents.Add(workspace.Agent{Name: name, Command: "acp --stdio"}); err != nil {
			t.Fatal(err)
		}
	}
	a.agentRegistryOpen = false
	a.settingsOpen = true
	a.settingsSection = settingsAgent
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	first, ok := tt.Find("Agent 长长长0")
	if !ok {
		t.Fatalf("the agents are not drawn: %v", tt.Texts())
	}
	// Scrolling the section brings in the agents the window cannot hold
	// at once.
	for range 4 {
		tt.Scroll(420, 400, 0, 120)
		tt.Frame()
	}
	firstAgain, ok := tt.Find("Agent 长长长0")
	if !ok || firstAgain.Y >= first.Y {
		t.Fatalf("the section did not scroll: %+v, not %+v", firstAgain, first)
	}
	last, ok := tt.Find("Agent 长长长15")
	if !ok || last.Y > 700 {
		t.Fatalf("the last agent is not in the window: %v %+v", ok, last)
	}
}

func TestTerminalThemeIsIndependentAndPersists(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.settingsOpen, a.settingsSection, a.settingsQuery = true, settingsLook, "终端配色"
	tt := ui.NewTester(a.view, 800, 600)
	tt.Frame()
	if err := tt.Click("终端配色：浅色"); err != nil {
		t.Fatal(err)
	}
	if a.terminalTheme != terminalLight || a.themeID != "vael-dark" {
		t.Fatalf("terminal=%v editor=%v", a.terminalTheme, a.themeID)
	}
	a.toggleDark()
	if a.terminalTheme != terminalLight {
		t.Fatal("followed a window theme change")
	}
	restored, _ := testDispatchApp(t)
	restored.applyLayout(a.snapshot())
	if restored.terminalTheme != terminalLight {
		t.Fatal("lost terminal theme")
	}
	restored.resetSettingsSection(settingsLook)
	if restored.terminalTheme != terminalFollow || terminalColors(terminalFollow) != nil {
		t.Fatal("appearance reset did not restore default")
	}
}
