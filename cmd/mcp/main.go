// Command mcp is FlowBoard's MCP server: a stdio JSON-RPC endpoint that exposes
// the issue domain to AI agents. It contains NO business logic of its own — each
// tool call routes through the exact same issues.* contracts the web UI uses,
// under RoleAPI. That is FlowBoard's thesis: one Go command layer powers every
// surface (web form, command palette, automation, and MCP tool alike).
//
// Transport: newline-delimited JSON-RPC 2.0 over stdin/stdout (MCP stdio), no
// third-party dependencies.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"strings"

	"gowdk-flowboard/src/issues"
)

const (
	serverName      = "flowboard-mcp"
	serverVersion   = "0.1.0"
	protocolVersion = "2024-11-05"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func main() {
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 1<<20)
	out := bufio.NewWriter(os.Stdout)
	ctx := context.Background()

	for in.Scan() {
		line := strings.TrimSpace(in.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			continue
		}
		// Notifications (no id, e.g. notifications/initialized) get no response.
		if len(req.ID) == 0 {
			continue
		}
		resp := dispatch(ctx, req)
		encoded, err := json.Marshal(resp)
		if err != nil {
			continue
		}
		out.Write(encoded)
		out.WriteByte('\n')
		out.Flush()
	}
}

func dispatch(ctx context.Context, req rpcRequest) rpcResponse {
	resp := rpcResponse{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		resp.Result = map[string]any{
			"protocolVersion": protocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": serverName, "version": serverVersion},
		}
	case "ping":
		resp.Result = map[string]any{}
	case "tools/list":
		resp.Result = map[string]any{"tools": toolDefinitions()}
	case "tools/call":
		resp.Result = callTool(ctx, req.Params)
	default:
		resp.Error = &rpcError{Code: -32601, Message: "method not found: " + req.Method}
	}
	return resp
}

func toolDefinitions() []map[string]any {
	return []map[string]any{
		{
			"name":        "get_board",
			"description": "Return the full FlowBoard Kanban board (all columns and issues) as JSON.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"name":        "create_issue",
			"description": "Create an issue. Runs the same CreateIssue command as the web UI.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title":  map[string]any{"type": "string", "description": "Issue title"},
					"status": map[string]any{"type": "string", "description": "backlog|todo|in_progress|review|done", "default": "todo"},
				},
				"required": []string{"title"},
			},
		},
		{
			"name":        "move_issue",
			"description": "Move an issue to another column. Runs the same MoveIssue command as the web UI.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"issue_id":  map[string]any{"type": "string", "description": "e.g. FB-1"},
					"to_status": map[string]any{"type": "string", "description": "backlog|todo|in_progress|review|done"},
				},
				"required": []string{"issue_id", "to_status"},
			},
		},
	}
}

func callTool(ctx context.Context, raw json.RawMessage) map[string]any {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return toolError("invalid tools/call params")
	}

	switch params.Name {
	case "get_board":
		board, err := issues.APIBoard(ctx)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(board)

	case "create_issue":
		var args struct {
			Title  string `json:"title"`
			Status string `json:"status"`
		}
		_ = json.Unmarshal(params.Arguments, &args)
		result, err := issues.APICreateIssue(ctx, issues.CreateIssue{Title: args.Title, Status: args.Status})
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(result)

	case "move_issue":
		var args struct {
			IssueID  string `json:"issue_id"`
			ToStatus string `json:"to_status"`
		}
		_ = json.Unmarshal(params.Arguments, &args)
		result, err := issues.APIMoveIssue(ctx, issues.MoveIssue{IssueID: args.IssueID, ToStatus: args.ToStatus})
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(result)

	default:
		return toolError("unknown tool: " + params.Name)
	}
}

func toolJSON(v any) map[string]any {
	encoded, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return toolError(err.Error())
	}
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": string(encoded)}},
	}
}

func toolError(msg string) map[string]any {
	return map[string]any{
		"isError": true,
		"content": []map[string]any{{"type": "text", "text": msg}},
	}
}
