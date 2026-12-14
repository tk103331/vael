package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/textproto"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

type httpFileRequest struct {
	method, url, body string
	headers           http.Header
}

var httpVariable = regexp.MustCompile(`\{\{([A-Za-z_][A-Za-z0-9_.-]*)\}\}`)

func isHTTPFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".http" || ext == ".rest"
}

// parseHTTPFileRequest reads the request block containing cursorLine and
// expands file variables declared as @name = value.
func parseHTTPFileRequest(text string, cursorLine int) (httpFileRequest, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	vars := map[string]string{}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "@") {
			continue
		}
		name, value, ok := strings.Cut(strings.TrimPrefix(trimmed, "@"), "=")
		if ok && strings.TrimSpace(name) != "" {
			vars[strings.TrimSpace(name)] = strings.TrimSpace(value)
		}
	}
	resolve := func(value string) string {
		return httpVariable.ReplaceAllStringFunc(value, func(match string) string {
			parts := httpVariable.FindStringSubmatch(match)
			if len(parts) == 2 {
				if value, ok := vars[parts[1]]; ok {
					return value
				}
			}
			return match
		})
	}

	start, end := 0, len(lines)
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "###") {
			if i < cursorLine {
				start = i + 1
			} else if i >= cursorLine {
				end = i
				break
			}
		}
	}
	block := lines[start:end]
	requestLine := -1
	for i, line := range block {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "@") {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) >= 2 && isHTTPMethod(fields[0]) {
			requestLine = i
			break
		}
	}
	if requestLine < 0 {
		return httpFileRequest{}, fmt.Errorf("光标所在区块里没有 HTTP 请求")
	}
	fields := strings.Fields(strings.TrimSpace(block[requestLine]))
	req := httpFileRequest{method: strings.ToUpper(fields[0]), url: resolve(fields[1]), headers: make(http.Header)}
	if strings.Contains(req.url, "{{") {
		return httpFileRequest{}, fmt.Errorf("请求 URL 含有未定义的变量：%s", req.url)
	}
	separator := -1
	for i := requestLine + 1; i < len(block); i++ {
		if strings.TrimSpace(block[i]) == "" {
			separator = i
			break
		}
		line := strings.TrimSpace(block[i])
		if strings.HasPrefix(line, "#") {
			continue
		}
		name, value, ok := strings.Cut(line, ":")
		if ok {
			req.headers.Add(textproto.CanonicalMIMEHeaderKey(strings.TrimSpace(name)), resolve(strings.TrimSpace(value)))
		}
	}
	if separator >= 0 && separator+1 < len(block) {
		body := strings.Join(block[separator+1:], "\n")
		if strings.HasPrefix(strings.TrimSpace(body), "< ") {
			return httpFileRequest{}, fmt.Errorf("暂不支持从文件载入请求体")
		}
		req.body = resolve(strings.TrimSpace(body))
		if strings.Contains(req.body, "{{") {
			return httpFileRequest{}, fmt.Errorf("请求体含有未定义的变量")
		}
	}
	return req, nil
}

func isHTTPMethod(method string) bool {
	switch strings.ToUpper(method) {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete,
		http.MethodHead, http.MethodOptions, "TRACE", "CONNECT":
		return true
	default:
		return false
	}
}

func (a *app) runHTTPAtCursor() {
	tab := a.active()
	if tab == nil || tab.state == nil || !isHTTPFile(tab.path) {
		a.message, a.messageKind = "请先打开 .http 或 .rest 文件。", "info"
		return
	}
	pos := tab.state.CursorPos()
	req, err := parseHTTPFileRequest(tab.state.Buffer.String(), pos.Line)
	if err != nil {
		a.cancelHTTP()
		a.httpDuration, a.httpRequestURL = 0, ""
		a.httpError = err.Error()
		a.httpStatus, a.httpResponse = "", ""
		a.showBottomPanel("http-client")
		return
	}
	a.sendHTTPRequest(req)
}

func (a *app) cancelHTTP() {
	if a.httpCancel != nil {
		a.httpCancel()
	}
	a.httpCancel, a.httpLoading = nil, false
	a.httpRequestID++
}

func (a *app) sendHTTPRequest(spec httpFileRequest) {
	a.cancelHTTP()
	ctx, cancel := context.WithTimeout(a.projectCtx, 45*time.Second)
	a.httpCancel = cancel
	id, generation := a.httpRequestID, a.generation
	a.httpLoading, a.httpError = true, ""
	a.httpStatus, a.httpResponse, a.httpRequestURL = "", "", spec.method+" "+spec.url
	a.httpDuration = 0
	a.showBottomPanel("http-client")
	go func() {
		started := time.Now()
		request, err := http.NewRequestWithContext(ctx, spec.method, spec.url, strings.NewReader(spec.body))
		if err == nil {
			request.Header = spec.headers.Clone()
		}
		var response *http.Response
		if err == nil {
			response, err = (&http.Client{}).Do(request)
		}
		status, output := "", ""
		if err == nil {
			status = response.Status
			var body []byte
			body, err = io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
			response.Body.Close()
			if len(body) > 1<<20 {
				body = body[:1<<20]
				output += "[响应正文超过 1 MiB，已截断]\n"
			}
			if err == nil {
				var pretty bytes.Buffer
				if json.Indent(&pretty, body, "", "  ") == nil && json.Valid(body) {
					body = pretty.Bytes()
				}
				output += "响应头:\n"
				for name, values := range response.Header {
					for _, value := range values {
						output += name + ": " + value + "\n"
					}
				}
				output += "\n" + string(body)
			}
		}
		duration := time.Since(started).Milliseconds()
		if ctx.Err() == context.DeadlineExceeded {
			err = fmt.Errorf("请求超时")
		}
		cancel()
		a.update(func() {
			if id != a.httpRequestID || generation != a.generation {
				return
			}
			a.httpLoading, a.httpCancel = false, nil
			a.httpDuration = duration
			if err != nil {
				a.httpError = err.Error()
				return
			}
			a.httpStatus, a.httpResponse = status, output
		})
	}()
}

func (a *app) httpHeader(c *ui.Context, p palette) {
	ui.Text(c, "HTTP Client").FontSize(12).FontWeight(700).TextColor(p.text).SingleLine().MinWidth(0).Ellipsis("…").Grow(1)
	if a.httpLoading {
		ui.Text(c, "请求中…").FontSize(11).TextColor(p.muted)
		if iconButton(c, stopIcon, "取消请求", false, p) {
			a.cancelHTTP()
			a.httpStatus = "已取消"
		}
		return
	}
	if (a.httpRequestURL != "" || a.httpError != "") && iconButton(c, xCircleIcon, "清空响应", false, p) {
		a.httpStatus, a.httpRequestURL, a.httpResponse, a.httpError, a.httpDuration = "", "", "", "", 0
	}
	if iconButton(c, playIcon, "运行当前请求", false, p) {
		a.runHTTPAtCursor()
	}
}

func (a *app) httpClientView(c *ui.Context, p palette) {
	if a.httpRequestURL != "" {
		ui.Row(c).FillWidth().Height(26).Gap(6).Padding(0, 8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.httpRequestURL).FontSize(11).TextColor(p.muted).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(a.httpRequestURL)
			if a.httpStatus != "" {
				color, status := p.muted, a.httpStatus
				if status != "已取消" {
					color = p.success
					status += fmt.Sprintf(" · %d ms", a.httpDuration)
				}
				if strings.HasPrefix(status, "4") || strings.HasPrefix(status, "5") {
					color = p.warn
				}
				ui.Text(c, status).MaxWidth(140).SingleLine().Ellipsis("…").Tooltip(status).FontSize(11).TextColor(color)
			}
		})
	}
	ui.Scroll(c).Key(a.httpRequestID).FillWidth().Grow(1).MinHeight(0).Padding(6, 10).Children(func() {
		switch {
		case a.httpError != "":
			ui.Text(c, a.httpError).FillWidth().FontSize(11).TextColor(p.danger)
		case a.httpResponse != "":
			ui.Text(c, a.httpResponse).FillWidth().Font("monospace").FontSize(11).TextColor(p.text).LineHeight(1.45)
		case a.httpRequestURL == "":
			ui.Text(c, "打开 .http 或 .rest 文件，把光标放进请求区块，点击右上角运行。支持 ### 分隔、请求头、正文和 @变量。").FillWidth().FontSize(11).TextColor(p.muted)
		}
	})
}
