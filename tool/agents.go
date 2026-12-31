package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// chatAgent is a program on this machine that answers questions. It may read and nothing
// else: that is up to the program's own options, so each says what they really enforce.
type chatAgent interface {
	name() string // of the program, too
	title() string
	// risk says why an agent is only offered when serve is told to, "" for one that needn't.
	risk() string
	// dir is where it runs. It may prepare that in a.work, a private folder.
	dir(a asking) (string, error)
	limits() string // what it can do, in words for the reader
	// command builds the arguments and what goes to stdin. No shell is involved, and nothing
	// of the prompt is in the arguments. session continues a conversation, "" starts one.
	command(a asking) (args []string, stdin string)
	// events reads one line of the program's output.
	events(line []byte, emit func(answer))
	// help tells how the agent can look deeper into the trace, "" if it can't.
	help(a asking) string
}

type asking struct {
	root, trace, self, work string // self is this program
	prompt, session         string
	review                  bool // the trace is one
}

// tools are those that every agent gets for the recording.
func (a asking) tools() []string {
	if a.review {
		return []string{"outline", "show", "behaviour", "origin", "history", "findings"}
	}
	return []string{"outline", "show", "behaviour", "origin", "history"}
}
func (a asking) runs() string {
	if a.review {
		return "Each finding has recordings of its own, so name the finding and the run, before or after. "
	}
	return ""
}

// answer is a piece of what an agent does, as the page gets it: one JSON object per line.
type answer struct {
	K string `json:"k"` // session, changed, text, tool, denied, error, done
	T string `json:"t,omitempty"`
}

var chatAgents = []chatAgent{claude{}, antigravity{}, codex{}}

func jsonText(v any) string { b, _ := json.Marshal(v); return string(b) }

// doing says what a tool call is about, such as "Read orders/orders.go".
func doing(tool string, in map[string]any) string {
	for _, k := range []string{"file_path", "Path", "AbsolutePath", "path", "pattern", "query", "Query", "CommandLine", "command", "ids", "function", "url"} {
		var s string
		switch v := in[k].(type) {
		case string:
			s = v
		case []any:
			s = strings.Trim(jsonText(v), "[]")
		}
		if s != "" {
			return tool + " " + cut(s, 120)
		}
	}
	return tool
}

// ---- Claude Code

// claude runs with --restricted: no settings files, so no hooks of the user's, and file tools
// that stay in the folder. Only the three reading tools exist for it, next to the trace's own.
type claude struct{}

func (claude) name() string  { return "claude" }
func (claude) title() string { return "Claude Code" }
func (claude) risk() string  { return "" }
func (claude) limits() string {
	return "It can read files in the traced folder except .git, and what was recorded, nothing else. Your hooks, MCP servers and permission rules are off. Claude Code also sends your git user name, the branch, the status and the last commits."
}
func (claude) dir(a asking) (string, error) { return a.root, nil }
func (claude) command(a asking) ([]string, string) {
	mcp := jsonText(map[string]any{"mcpServers": map[string]any{"codetrace": map[string]any{"command": a.self, "args": []string{"mcp", "-t", a.trace}}}})
	args := []string{"-p", "--output-format", "stream-json", "--verbose", "--include-partial-messages",
		"--restricted", "--tools", "Read,Grep,Glob", "--permission-mode", "dontAsk", "--permission-prompts", "none",
		"--strict-mcp-config", "--mcp-config", mcp, "--allowedTools", "mcp__codetrace__" + strings.Join(a.tools(), ",mcp__codetrace__"),
		"--disallowedTools", "Read(**/.git),Read(**/.git/**)", // it can hold passwords. This counts for Grep, Glob and links, too
		"--disable-slash-commands", "--no-chrome"}
	if a.session != "" {
		args = append(args, "--resume", a.session)
	}
	return args, a.prompt
}
func (claude) help(a asking) string {
	return a.runs() + "The tools outline, show and behaviour of the MCP server codetrace give the whole recording: the call tree, one call with the lines that ran and all its values, and what one function did over all its calls. Its tool origin tells where a value came from, or that it is unknown, and history follows one object through the run."
}
func (claude) events(line []byte, emit func(answer)) {
	var e struct {
		Type, Subtype, Result string
		Session               string `json:"session_id"`
		Parent                string `json:"parent_tool_use_id"`
		IsError               bool   `json:"is_error"`
		Tool                  string `json:"tool_name"`
		Errors                []string
		Event                 struct {
			Type  string
			Delta struct{ Type, Text string }
			Block struct{ Type string } `json:"content_block"`
		}
		Message json.RawMessage
	}
	if json.Unmarshal(line, &e) != nil {
		return
	}
	switch {
	case e.Type == "system" && e.Subtype == "init":
		emit(answer{"session", e.Session})
	case e.Type == "system" && e.Subtype == "permission_denied":
		emit(answer{"denied", e.Tool})
	case e.Type == "stream_event" && e.Parent == "":
		if e.Event.Type == "content_block_start" && e.Event.Block.Type == "text" {
			emit(answer{"text", "\n\n"})
		}
		if e.Event.Delta.Type == "text_delta" {
			emit(answer{"text", e.Event.Delta.Text})
		}
	case e.Type == "assistant":
		var m struct {
			Content []struct {
				Type, Name string
				Input      map[string]any
			}
		}
		json.Unmarshal(e.Message, &m)
		for _, c := range m.Content {
			if c.Type == "tool_use" {
				emit(answer{"tool", doing(strings.ReplaceAll(strings.TrimPrefix(c.Name, "mcp__"), "__", " "), c.Input)})
			}
		}
	case e.Type == "result" && (e.IsError || e.Subtype != "success"):
		s := e.Result
		if s == "" {
			s = strings.Join(e.Errors, "; ")
		}
		if s == "" {
			s = "it ended with " + e.Subtype
		}
		emit(answer{"error", s})
	case e.Type == "result":
		emit(answer{K: "done"})
	}
}

// ---- Antigravity

// antigravity runs hooks and MCP servers that it finds in its folder or above, whatever its
// rules and its sandbox say. So it never gets to know the project's folder: it runs in an empty
// one, and reads through codetrace's own tools. The rules deny all else that can be denied.
type antigravity struct{}

func (antigravity) name() string  { return "agy" }
func (antigravity) title() string { return "Antigravity" }
func (antigravity) risk() string {
	return "it can search the web, and so send out what it has read, and your own Antigravity hooks, plugins and rules are active"
}
func (antigravity) limits() string {
	return "It runs in an empty folder and reads the project and what was recorded only through codetrace. Writing files, commands and opening web pages are denied. It can search the web, and so send out what it has read. Your own Antigravity hooks, plugins, rules and MCP servers still load."
}

func (antigravity) dir(a asking) (string, error) {
	d := filepath.Join(a.work, "agy")
	if err := os.MkdirAll(filepath.Join(d, ".agents"), 0o700); err != nil {
		return "", err
	}
	eager := map[string]any{} // else it would have to read about them in a file
	for _, t := range append(a.tools(), "list", "read", "grep") {
		eager[t] = map[string]any{"eager": true}
	}
	conf := jsonText(map[string]any{"mcpServers": map[string]any{"codetrace": map[string]any{"command": a.self, "args": []string{"mcp", "-t", a.trace, "-root", a.root}, "tools": eager}}})
	return d, replaceFile(filepath.Join(d, ".agents", "mcp_config.json"), conf)
}
func (antigravity) command(a asking) ([]string, string) {
	settings := jsonText(map[string]any{
		"agentMode": "", "toolPermission": "request-review", "allowNonWorkspaceAccess": false, "enableTerminalSandbox": true,
		"permissions": map[string]any{
			"allow": []string{"mcp(codetrace/*)"},
			"deny":  []string{"read_file(*)", "write_file(*)", "command(*)", "unsandboxed(*)", "read_url(*)", "execute_url(*)", "download_url(*)"},
		},
	})
	args := []string{"--no-server", "--sandbox", "--disable-slash-commands", "--settings", settings, "--input-format", "stream-json", "--output-format", "stream-json"}
	if a.session != "" {
		args = append(args, "--conversation", a.session)
	}
	return args, jsonText(map[string]any{"event": "user", "message": map[string]any{"content": a.prompt}}) + "\n"
}
func (antigravity) help(a asking) string {
	return a.runs() + "Your current folder is empty. Read the project only with the tools list, read and grep of the MCP server codetrace, with paths from the project's top. Its tools outline, show and behaviour give the whole recording: the call tree, one call with the lines that ran and all its values, and what one function did over all its calls. Its tool origin tells where a value came from, or that it is unknown, and history follows one object through the run. Your own tools for files, commands and web pages are denied."
}
func (antigravity) events(line []byte, emit func(answer)) {
	var e struct {
		Event string
		ID    string `json:"conversation_id"`
		Step  struct {
			State string
			Type  string `json:"step_type"`
			Text  string `json:"text_delta"`
			Tool  struct {
				Name       string
				Parameters map[string]any
				Error      struct{ Message string }
			} `json:"tool_info"`
		} `json:"step_update"`
		Result struct {
			Status, Response, Error string
			Denied                  []struct {
				Name string `json:"display_name"`
			} `json:"denied_actions"`
		}
	}
	if json.Unmarshal(line, &e) != nil {
		return
	}
	switch e.Event {
	case "init":
		emit(answer{"session", e.ID})
	case "step_update":
		switch {
		case e.Step.Type == "agent_response" && e.Step.Text != "":
			emit(answer{"text", e.Step.Text})
		case e.Step.Type == "tool" && e.Step.State == "ACTIVE":
			emit(answer{"text", "\n\n"})
			emit(answer{"tool", doing(strings.ReplaceAll(e.Step.Tool.Name, "_", " "), e.Step.Tool.Parameters)})
		case e.Step.Type == "tool" && strings.Contains(strings.ToLower(e.Step.Tool.Error.Message), "denied"):
			emit(answer{"denied", strings.ReplaceAll(e.Step.Tool.Name, "_", " ")})
		}
	case "result":
		switch r := e.Result; {
		case r.Status != "SUCCESS":
			if r.Error == "" {
				r.Error = "it ended with " + r.Status
			}
			emit(answer{"error", r.Error})
		case strings.TrimSpace(r.Response) == "" && len(r.Denied) > 0:
			emit(answer{"error", "it stopped, because it wanted something that isn't allowed here: " + r.Denied[0].Name + "."})
		default:
			emit(answer{K: "done"})
		}
	}
}

// ---- Codex

// codex follows its documentation and hasn't been run. It reads by running commands, in its
// own sandbox that can't write or use the network. Without the user's configuration it starts
// no MCP servers, which would run outside of that sandbox.
type codex struct{}

func (codex) name() string  { return "codex" }
func (codex) title() string { return "Codex" }
func (codex) risk() string {
	return "codetrace hasn't been tested with it, it can read files outside the traced folder, and what a repository can make it do isn't known"
}
func (codex) dir(a asking) (string, error) { return a.root, nil }
func (codex) limits() string {
	return "It reads by running commands, inside Codex's read-only sandbox, which can see files outside the traced folder. By its documentation your Codex configuration and MCP servers are off. Codetrace hasn't been tested with Codex, and what a repository can make it do isn't known."
}
func (codex) command(a asking) ([]string, string) {
	args := []string{"exec", "--json", "--sandbox", "read-only", "--skip-git-repo-check", "--ignore-user-config", "--ignore-rules", "-C", a.root}
	if a.session != "" {
		args = append(args, "resume", a.session)
	}
	return append(args, "-"), a.prompt
}
func (codex) help(a asking) string {
	at := a.trace
	if a.review {
		at += "#ID" // or #ID/after
	}
	return a.runs() + "These commands show the whole recording: " + strconv.Quote(a.self) + " outline -t " + strconv.Quote(at) + " for the call tree, the same with show ID for one call, with behaviour NAME for what one function did over all its calls, with origin ID NAME for where a value came from, which can be unknown, and with history for the objects that changed or history ID for one of them."
}
func (codex) events(line []byte, emit func(answer)) {
	var e struct {
		Type, Message string
		Thread        string `json:"thread_id"`
		Error         struct{ Message string }
		Item          struct {
			Type, Text, Command, Tool, Query string
		}
	}
	if json.Unmarshal(line, &e) != nil {
		return
	}
	switch e.Type {
	case "thread.started":
		emit(answer{"session", e.Thread})
	case "item.started":
		switch e.Item.Type {
		case "command_execution":
			emit(answer{"tool", "run " + cut(e.Item.Command, 120)})
		case "web_search":
			emit(answer{"tool", "web search " + cut(e.Item.Query, 120)})
		}
	case "item.completed":
		if e.Item.Type == "agent_message" {
			emit(answer{"text", "\n\n" + e.Item.Text})
		}
	case "turn.failed":
		emit(answer{"error", e.Error.Message})
	case "error":
		emit(answer{"error", e.Message})
	case "turn.completed":
		emit(answer{K: "done"})
	}
}
