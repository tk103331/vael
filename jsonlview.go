package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type jsonlRow struct {
	line     int // 1-based line number in source
	raw      string
	cells    map[string]string
	pretty   string
	parseErr string
}

type jsonlState struct {
	version    uint64
	parsed     bool
	columns    []string
	rows       []jsonlRow
	selected   int
	query      string
	splitShare float32
}

func jsonlExt(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jsonl", ".ndjson":
		return true
	}
	return false
}

func formatJSONCell(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		s := strings.ReplaceAll(x, "\n", "↵")
		if len(s) > 120 {
			return s[:120] + "…"
		}
		return s
	case bool:
		if x {
			return "true"
		}
		return "false"
	case float64:
		if x == float64(int64(x)) {
			return fmt.Sprintf("%d", int64(x))
		}
		return fmt.Sprintf("%g", x)
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return fmt.Sprint(x)
		}
		s := string(b)
		if len(s) > 120 {
			return s[:120] + "…"
		}
		return s
	}
}

// parseJSONL parses JSON Lines / NDJSON text into columns and rows while
// keeping malformed lines visible with their error message.
func parseJSONL(text string) (columns []string, rows []jsonlRow) {
	seenCols := map[string]bool{}
	const maxCols = 32
	for idx, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		row := jsonlRow{line: idx + 1, raw: trimmed, cells: map[string]string{}}
		var obj map[string]any
		if err := json.Unmarshal([]byte(trimmed), &obj); err == nil && obj != nil {
			// Preserve key order from the raw JSON object when discovering columns.
			dec := json.NewDecoder(strings.NewReader(trimmed))
			if tok, err := dec.Token(); err == nil && tok == json.Delim('{') {
				for dec.More() {
					keyTok, err := dec.Token()
					if err != nil {
						break
					}
					var dummy json.RawMessage
					if err := dec.Decode(&dummy); err != nil {
						break
					}
					if k, ok := keyTok.(string); ok && !seenCols[k] && len(columns) < maxCols {
						seenCols[k] = true
						columns = append(columns, k)
					}
				}
			}
			for k, v := range obj {
				row.cells[k] = formatJSONCell(v)
				if !seenCols[k] && len(columns) < maxCols {
					seenCols[k] = true
					columns = append(columns, k)
				}
			}
		} else {
			var anyVal any
			if err2 := json.Unmarshal([]byte(trimmed), &anyVal); err2 == nil {
				if !seenCols["value"] {
					seenCols["value"] = true
					columns = append(columns, "value")
				}
				row.cells["value"] = formatJSONCell(anyVal)
			} else {
				row.parseErr = err2.Error()
			}
		}
		var pretty bytes.Buffer
		if json.Indent(&pretty, []byte(trimmed), "", "  ") == nil {
			row.pretty = pretty.String()
		} else {
			row.pretty = trimmed
		}
		rows = append(rows, row)
	}
	return columns, rows
}

func (f *fileTab) ensureJSONLParsed() {
	if f == nil || f.state == nil {
		return
	}
	ver := f.state.Buffer.Version()
	if f.jsonl.parsed && f.jsonl.version == ver {
		return
	}
	f.jsonl.columns, f.jsonl.rows = parseJSONL(f.state.Buffer.String())
	f.jsonl.version = ver
	f.jsonl.parsed = true
	if f.jsonl.splitShare <= 0 || f.jsonl.splitShare >= 100 {
		f.jsonl.splitShare = 68
	}
	if f.jsonl.selected >= len(f.jsonl.rows) {
		f.jsonl.selected = max(0, len(f.jsonl.rows)-1)
	}
}

func (a *app) jsonlPreviewView(c *ui.Context, p palette, f *fileTab, pane int) {
	if f == nil || f.state == nil {
		return
	}
	f.ensureJSONLParsed()
	query := strings.ToLower(strings.TrimSpace(f.jsonl.query))
	var shown []int
	for i, row := range f.jsonl.rows {
		if query == "" || strings.Contains(strings.ToLower(row.raw), query) {
			shown = append(shown, i)
		}
	}
	if f.jsonl.selected < 0 || f.jsonl.selected >= len(shown) {
		f.jsonl.selected = 0
	}

	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		// Toolbar
		ui.Row(c).FillWidth().Height(32).Shrink(0).Padding(0, 10).Gap(8).AlignItems(ui.Center).
			Background(p.wash).BorderWidth(0, 0, 1, 0).BorderColor(p.edge).Children(func() {
			ui.TextInput(c.Key(f), &f.jsonl.query).Width(220).Height(24).Padding(2, 6).Placeholder("过滤记录…").Label("过滤 JSONL")
			ui.Textf(c, "%d / %d 行 · %d 列", len(shown), len(f.jsonl.rows), len(f.jsonl.columns)).
				FontSize(11).TextColor(p.muted).FontFeatures("tnum")
			ui.Spacer(c)
			if len(shown) > 0 {
				row := f.jsonl.rows[shown[f.jsonl.selected]]
				if quiet(c, "复制选中 JSON", false, p) {
					mygo.Clipboard.WriteText(row.pretty)
					a.message, a.messageKind = fmt.Sprintf("已复制第 %d 行 JSON。", row.line), "success"
				}
				if quiet(c, "跳转到源码", false, p) {
					a.focusPane = pane
					f.view = viewText
					f.state.GoTo(editor.Pos{Line: max(0, row.line-1), Col: 0})
					a.panelFocus = "editor"
				}
			}
		})

		if len(shown) == 0 {
			ui.Text(c, "没有匹配的 JSONL 记录。").FontSize(12).TextColor(p.muted).Padding(16)
			return
		}

		tableView := func() {
			colWidth := float32(160)
			lineColW := float32(52)
			totalW := lineColW + float32(len(f.jsonl.columns))*colWidth + 16
			if len(f.jsonl.columns) == 0 {
				totalW = 500
			}
			ui.ScrollBoth(c).Key("jsonl-table").Fill().Children(func() {
				ui.Column(c).Width(totalW).Children(func() {
					// Header row
					ui.Row(c).FillWidth().Height(28).Shrink(0).Padding(0, 8).Background(p.wash).
						BorderWidth(0, 0, 1, 0).BorderColor(p.edge).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "#").Font("monospace").FontSize(10.5).FontWeight(700).TextColor(p.muted).Width(lineColW).Shrink(0)
						for _, col := range f.jsonl.columns {
							ui.Text(c, col).Font("monospace").FontSize(11).FontWeight(700).TextColor(p.text).
								Width(colWidth).Shrink(0).Padding(0, 6).SingleLine().Ellipsis("…").Tooltip(col)
						}
					})
					// Data rows (render up to 2000 rows smoothly)
					limit := min(len(shown), 2000)
					for idx := 0; idx < limit; idx++ {
						rowIdx := shown[idx]
						row := f.jsonl.rows[rowIdx]
						selected := idx == f.jsonl.selected
						btn := ui.ButtonBase(c.Key(row.line)).FillWidth().Height(26).Padding(0, 8).
							AlignItems(ui.Center).Label(fmt.Sprintf("第 %d 行", row.line))
						if selected {
							btn.Background(p.selected)
						} else if btn.Hovered() {
							btn.Background(p.edge)
						}
						btn.Children(func() {
							ui.Textf(c, "%d", row.line).Font("monospace").FontSize(10.5).TextColor(p.muted).Width(lineColW).Shrink(0)
							if row.parseErr != "" {
								ui.Text(c, "解析错误: "+row.parseErr).FontSize(11).TextColor(p.danger).SingleLine().Ellipsis("…")
								return
							}
							for _, col := range f.jsonl.columns {
								val := row.cells[col]
								ui.Text(c, val).Font("monospace").FontSize(11).TextColor(p.text).
									Width(colWidth).Shrink(0).Padding(0, 6).SingleLine().Ellipsis("…")
							}
						})
						if btn.DoubleClicked() {
							a.focusPane = pane
							f.view = viewText
							f.state.GoTo(editor.Pos{Line: max(0, row.line-1), Col: 0})
							a.panelFocus = "editor"
						} else if btn.Clicked() {
							f.jsonl.selected = idx
						}
					}
					if len(shown) > limit {
						ui.Textf(c, "仅显示前 %d 行（共 %d 行），请使用上方过滤框缩小范围。", limit, len(shown)).
							FontSize(11).TextColor(p.muted).Padding(8)
					}
				})
			})
		}

		detailView := func() {
			row := f.jsonl.rows[shown[f.jsonl.selected]]
			ui.Column(c).Fill().Background(p.wash).Children(func() {
				ui.Row(c).FillWidth().Height(26).Shrink(0).Padding(0, 10).Gap(8).AlignItems(ui.Center).
					BorderWidth(0, 0, 1, 0).BorderColor(p.edge).Children(func() {
					ui.Textf(c, "第 %d 行详情", row.line).FontSize(11).FontWeight(650).TextColor(p.text)
					if row.parseErr != "" {
						ui.Text(c, row.parseErr).FontSize(10.5).TextColor(p.danger).SingleLine().Ellipsis("…")
					}
				})
				ui.ScrollBoth(c).Key(row.line).FillWidth().Grow(1).MinHeight(0).Padding(8, 12).Children(func() {
					ui.Text(c, row.pretty).Font("monospace").FontSize(11.5).TextColor(p.text)
				})
			})
		}

		ui.SplitVerticalPercent(c, &f.jsonl.splitShare, tableView, detailView).
			SplitLimits(ui.SplitLimits{FirstMin: 100, SecondMin: 80}).
			SplitReset(68).FillWidth().Grow(1).MinHeight(0).Label("JSONL 表格与详情分隔条")
	})
}
