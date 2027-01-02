//go:build integration

package e2e

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	adminv1 "github.com/luminyra/murmur/api/gen/go/murmur/admin/v1"
	murmursdk "github.com/luminyra/murmur/sdk/go"
)

// mcp asks the console's MCP endpoint as the holder of token.
func (e *env) mcp(token, method string, params any) map[string]any {
	e.t.Helper()
	headers := bearer(token)
	headers["User-Agent"] = "claude-code/2.0"
	code, answer := e.call(http.MethodPost, "/console/mcp", headers, map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	result, ok := answer["result"].(map[string]any)
	if code != http.StatusOK || !ok {
		e.t.Fatalf("%s: %d %v", method, code, answer)
	}
	return result
}

// tool calls a tool of the console, and returns what a model reads and whether
// it is an error.
func (e *env) tool(token, name string, args map[string]any) (string, bool) {
	e.t.Helper()
	result := e.mcp(token, "tools/call", map[string]any{"name": name, "arguments": args})
	content := result["content"].([]any)
	failed, _ := result["isError"].(bool)
	return content[0].(map[string]any)["text"].(string), failed
}

// mcpStatus is the HTTP status that the console's MCP endpoint answers.
func (e *env) mcpStatus(token string) int {
	e.t.Helper()
	req, err := http.NewRequestWithContext(e.t.Context(), http.MethodPost, "http://"+e.addrs["http"].String()+"/console/mcp",
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// An AI does with tools what its operator does in the console, and the audit
// log tells the two apart.
func TestConsoleMCP(t *testing.T) {
	d := openDesk(t, settings{app: withReports})
	for who, token := range map[string]string{"no one": "", "a backend": shopKey, "a user": d.token(shop, "root"), "nonsense": "x.y.z"} {
		if code := d.mcpStatus(token); code != http.StatusUnauthorized {
			t.Errorf("tools/list as %s: %d", who, code)
		}
	}
	admin, viewer, nobody := d.operator("root", "murmur.admin"), d.operator("eve", "murmur.viewer"), d.operator("mallory")
	if list := d.mcp(viewer, "tools/list", map[string]any{})["tools"].([]any); len(list) != len(adminv1.AdminService_ServiceDesc.Methods) {
		t.Errorf("%d tools", len(list))
	}

	post := d.post("ann", murmursdk.Everyone("buy this"))
	of := func(more map[string]any) map[string]any {
		more["appId"] = shop
		return more
	}
	if text, failed := d.tool(viewer, "list_posts", of(map[string]any{"pageSize": 5, "state": "STATE_LIVE"})); failed || !strings.Contains(text, post) {
		t.Errorf("list_posts: %s", text)
	}
	down := of(map[string]any{"id": post, "reason": "spam"})
	for who, token := range map[string]string{"viewer": viewer, "no role": nobody} {
		if text, failed := d.tool(token, "take_down_post", down); !failed || !strings.Contains(text, "MURMUR_FORBIDDEN") {
			t.Errorf("take_down_post with %s: %s", who, text)
		}
	}
	// What murmur says of a mistake reaches the model.
	if text, failed := d.tool(admin, "take_down_post", of(map[string]any{"id": "nothing", "reason": "spam"})); !failed || !strings.Contains(text, "MURMUR_") {
		t.Errorf("take_down_post of nothing: %s", text)
	}
	if text, failed := d.tool(admin, "take_down_post", down); failed || !strings.Contains(text, "STATE_TAKEN_DOWN") {
		t.Errorf("take_down_post: %s", text)
	}
	other := d.post("ann", murmursdk.Everyone("buy that"))
	must[*adminv1.Post](t)(d.TakeDownPost(d.admin, &adminv1.TakeDownPostRequest{AppId: shop, Id: other, Reason: "spam"}))

	rows, err := d.db.QueryContext(t.Context(), "SELECT resource_id, client_ip, user_agent FROM murmur_audit WHERE action = 'post.delete' AND actor_id = 'root' ORDER BY recorded_at, id")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var log []string
	for rows.Next() {
		var id, ip, agent string
		if err := rows.Scan(&id, &ip, &agent); err != nil {
			t.Fatal(err)
		}
		log = append(log, id+"|"+ip+"|"+agent)
	}
	if want := []string{post + "|127.0.0.1|mcp claude-code/2.0", other + "|127.0.0.1|"}; rows.Err() != nil || !slices.Equal(log, want) {
		t.Errorf("audit log: %q, want %q, %v", log, want, rows.Err())
	}
}
