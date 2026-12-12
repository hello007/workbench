//go:build !test

package service

// ACP P1 本地 stdio MCP server（主 exe 隐藏子命令 --mcp-bridge 运行）。
//
// 协议：MCP JSON-RPC 2.0 over stdio（每行一条 JSON）。只实现 P1 必需的
// initialize / notifications/initialized / tools/list / tools/call 四个方法。
// tools/call 经本地回环 HTTP 转发给主进程 ChatService（token 从环境注入），
// 主进程执行委派并把结果回传，bridge 转成 MCP tool_result 文本送回 claude。
//
// 边界：本文件是工具面传输骨架，不实现委派业务逻辑；业务在 chat_delegation.go。
// 与 AiFunctionService 零耦合（不复用 buildClaudeArgs / parseStreamLine）。

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const mcpProtocolVersion = "2025-11-25"

// mcpRequest / mcpResponse MCP JSON-RPC 消息骨架。
type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpError       `json:"error,omitempty"`
}

type mcpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// mcpToolDescription tools/list 返回的工具描述。
type mcpToolDescription struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// RunChatMcpBridge 以 stdio MCP server 形态运行直到 stdin 关闭。
// 由 main.go 在检测到 --mcp-bridge 时调用，调用后不返回（os.Exit 由 main 处理）。
func RunChatMcpBridge() error {
	addr := os.Getenv(chatMcpIPCAddrEnv)
	token := os.Getenv(chatMcpIPCTokenEnv)
	// 父会话 id 由 --mcp-config env 注入（阶段 2）：本 bridge 只服务该父会话
	// 拉起的 claude 进程，tools/call 回传时带上它建立父子投影。
	bridge := &chatMcpBridge{
		addr:            addr,
		token:           token,
		parentSessionID: os.Getenv(chatMcpIPCParentSessionEnv),
		client:          &http.Client{Timeout: chatDelegateWaitTimeoutMax + 10*time.Second},
	}

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var req mcpRequest
		if err := json.Unmarshal(line, &req); err != nil {
			bridge.send(mcpResponse{JSONRPC: "2.0", Error: &mcpError{Code: -32700, Message: "parse error"}})
			continue
		}
		resp := bridge.handle(req)
		// JSON-RPC 通知无 id，不回包（回包会让 claude 报 unexpected response）。
		if len(req.ID) == 0 && req.Method == "notifications/initialized" {
			continue
		}
		bridge.send(resp)
	}
	return scanner.Err()
}

type chatMcpBridge struct {
	addr            string
	token           string
	parentSessionID string // 父会话 id（--mcp-config env 注入，tools/call 回传用）
	client          *http.Client
}

func (b *chatMcpBridge) send(resp mcpResponse) {
	data, err := json.Marshal(resp)
	if err != nil {
		return
	}
	_, _ = os.Stdout.Write(append(data, '\n'))
}

func (b *chatMcpBridge) handle(req mcpRequest) mcpResponse {
	switch req.Method {
	case "initialize":
		return mcpResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{
			"protocolVersion": mcpProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "workbench-delegate", "version": "1.0.0"},
		}}
	case "notifications/initialized":
		// 通知无 id，无需回包（本分支不会到达 send——handle 返回后由调用方判断）。
		return mcpResponse{}
	case "tools/list":
		return mcpResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{
			"tools": []mcpToolDescription{
				{
					Name:        chatToolDelegateTask,
					Description: "委派一个子任务给独立会话执行。task 为任务正文；role 取 general/review/research；mode 取 async(默认)/wait；requestId 为调用方稳定幂等键兼 task DAG 节点 ID；dependsOn 为依赖节点 requestId 列表，全部依赖 done 后才启动（成环拒绝，依赖失败保持等待）。",
					InputSchema: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"task":      map[string]any{"type": "string", "description": "委派任务正文"},
							"role":      map[string]any{"type": "string", "enum": []string{chatDelegateRoleGeneral, chatDelegateRoleReview, chatDelegateRoleResearch}},
							"mode":      map[string]any{"type": "string", "enum": []string{chatDelegateModeAsync, chatDelegateModeWait}},
							"timeoutMs": map[string]any{"type": "integer", "description": "wait 模式等待上限，最大 45000"},
							"requestId": map[string]any{"type": "string", "description": "调用方稳定幂等键，同时作为 task DAG 节点 ID"},
							"dependsOn": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "依赖节点的 requestId 列表；未知依赖可先声明后注册，依赖全部 done 后自动衔接启动"},
						},
						"required": []string{"task"},
					},
				},
				{
					Name:        chatToolTaskStatus,
					Description: "查询委派子任务状态。requestId 或 childSessionId 二选一。",
					InputSchema: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"requestId":      map[string]any{"type": "string"},
							"childSessionId": map[string]any{"type": "string"},
						},
					},
				},
				{
					Name:        chatToolTaskCancel,
					Description: "取消委派子任务。requestId 或 childSessionId 二选一。",
					InputSchema: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"requestId":      map[string]any{"type": "string"},
							"childSessionId": map[string]any{"type": "string"},
						},
					},
				},
			},
		}}
	case "tools/call":
		return b.handleToolCall(req)
	default:
		// server/discover 等探测方法：返回 Method not found，不阻断 initialize。
		if len(req.ID) == 0 {
			return mcpResponse{}
		}
		return mcpResponse{JSONRPC: "2.0", ID: req.ID, Error: &mcpError{Code: -32601, Message: "Method not found"}}
	}
}

// handleToolCall 把 tools/call 转成主进程 IPC 请求，结果转 MCP tool_result。
func (b *chatMcpBridge) handleToolCall(req mcpRequest) mcpResponse {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return mcpResponse{JSONRPC: "2.0", ID: req.ID, Error: &mcpError{Code: -32602, Message: "invalid params"}}
	}
	if b.addr == "" || b.token == "" {
		return b.toolTextResult(req.ID, ChatDelegateResult{Status: chatDelegationFailed, Error: "MCP IPC 未配置"})
	}
	payload, err := json.Marshal(map[string]any{
		"tool":          params.Name,
		"chatSessionId": b.parentSessionID, // 父会话上下文由 --mcp-config env 注入，跨会话不串
		"params":        json.RawMessage(params.Arguments),
	})
	if err != nil {
		return mcpResponse{JSONRPC: "2.0", ID: req.ID, Error: &mcpError{Code: -32602, Message: "marshal params failed"}}
	}
	ctx, cancel := context.WithTimeout(context.Background(), b.client.Timeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+b.addr+"/delegate", bytes.NewReader(payload))
	if err != nil {
		return b.toolTextResult(req.ID, ChatDelegateResult{Status: chatDelegationFailed, Error: err.Error()})
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("X-Workbench-MCP-Token", b.token)
	resp, err := b.client.Do(httpReq)
	if err != nil {
		return b.toolTextResult(req.ID, ChatDelegateResult{Status: chatDelegationFailed, Error: "IPC 调用失败: " + err.Error()})
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return b.toolTextResult(req.ID, ChatDelegateResult{Status: chatDelegationFailed, Error: "读取 IPC 响应失败: " + err.Error()})
	}
	if resp.StatusCode != http.StatusOK {
		return b.toolTextResult(req.ID, ChatDelegateResult{Status: chatDelegationFailed, Error: fmt.Sprintf("IPC 状态 %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))})
	}
	var result ChatDelegateResult
	if err := json.Unmarshal(body, &result); err != nil {
		return b.toolTextResult(req.ID, ChatDelegateResult{Status: chatDelegationFailed, Error: "解析 IPC 响应失败: " + err.Error()})
	}
	return b.toolTextResult(req.ID, result)
}

func (b *chatMcpBridge) toolTextResult(id json.RawMessage, result ChatDelegateResult) mcpResponse {
	text, _ := json.Marshal(result)
	isError := result.Status == chatDelegationFailed
	return mcpResponse{JSONRPC: "2.0", ID: id, Result: map[string]any{
		"content": []map[string]any{{"type": "text", "text": string(text)}},
		"isError": isError,
	}}
}
