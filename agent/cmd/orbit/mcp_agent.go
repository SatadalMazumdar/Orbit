// SPDX-License-Identifier: GPL-3.0-or-later

package main

// Agent message tools of `Orbit mcp` (docs/NOTES.md 6): an alert, a question the user answers from any
// device, a completion report, and "call me" (the phones ring, as a priority call). They use
// /api/x/v1/agent/messages. When Forge is installed, questions go through Forge's `ask` instead (mcp_forge.go).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// askWait is how long one ask / call_me / get_answer call waits before handing the agent an id to check later:
// under the tool timeouts clients use (Claude Code's is long; others' are a few minutes).
var askWait = 4 * time.Minute

func init() {
	mcpTools = append(mcpTools, mcpAgentTools...)
	for k, v := range map[string]noteTool{"alert": (*mcpServer).agentAlert, "ask": (*mcpServer).agentAsk,
		"get_answer": (*mcpServer).agentGetAnswer, "report": (*mcpServer).agentReport, "call_me": (*mcpServer).agentCallMe} {
		mcpNoteHandlers[k] = v
	}
}

var levelSchema = map[string]any{"type": "string", "enum": []string{"info", "success", "warn", "error"}, "default": "info"}

var mcpAgentTools = []map[string]any{
	{"name": "alert", "description": "Show the user an important message: an island card and notification on this computer (the full page opens " +
		"over everything only if the user turned that on), plus a notification on all their devices. For things they must see now; prefer notify for routine news.",
		"inputSchema": schema(map[string]any{"title": str("Headline: a few words, under 60 characters, one line (it is shown in bold). Put everything else in message."), "message": str("Details, Markdown: what happened and what the user should do."), "level": levelSchema,
			"devices": map[string]any{"type": "string", "enum": []string{"all", "here"}, "default": "all"}}, "title")},
	{"name": "ask", "description": "Ask the user a question and wait for the answer. It shows as an urgent island card and notification on this computer (no window) and as a " +
		"notification on their devices; they can answer from any of them. Give options for quick answers; free text is " +
		"allowed when there are none (or with allow_text). Use when you're blocked on a decision only the user can make.",
		"inputSchema": schema(map[string]any{"question": str("The question itself, one short line under 80 characters (it is the bold title on the card and the call screen), e.g. \"Deploy billing to production now?\". Never put context here."), "details": str("Everything else, Markdown: the context, what each answer will do, what you recommend. Shown under the question."),
			"options":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": 6, "description": "Answer buttons."},
			"allow_text":      map[string]any{"type": "boolean", "description": "Also allow a typed answer (always on without options)."},
			"timeout_minutes": map[string]any{"type": "integer", "minimum": 1, "maximum": 1440, "default": 30}}, "question")},
	{"name": "get_answer", "description": "Check (and wait up to 4 minutes) for the answer to a question asked earlier with ask or call_me.",
		"inputSchema": schema(map[string]any{"id": str("The question's id.")}, "id")},
	{"name": "report", "description": "Send the user a completion report when you finish a substantial task: what was done, results, " +
		"what's left. Saved in their Orbit notes (Agents/Reports/) and shown in Orbit's agent inbox, with a notification.",
		"inputSchema": schema(map[string]any{"title": str("A few words, under 60 characters, e.g. \"Refactor of the billing module\"."),
			"summary": str("The report, Markdown: done, results (tests, numbers), open issues, next steps."),
			"status":  map[string]any{"type": "string", "enum": []string{"success", "partial", "failed"}, "default": "success"}}, "title", "summary")},
	{"name": "call_me", "description": "Call the user: their phones show a full-screen incoming call with your question and " +
		"ring as a priority call (through Silent / Do Not Disturb / Focus), and this computer shows an urgent island card; " +
		"they answer it like ask. Either call right away with a new question (question, options…) when it really can't wait " +
		"for a message, or ring about a question you asked earlier (question_id) that went unanswered. Prefer ask for " +
		"anything that can wait. Orbit limits calls (one per question; a few an hour; if the user enabled alarm mode the " +
		"same question may ring again every 2 minutes while unanswered) and refuses calls that break its rules, saying " +
		"when the next one is possible; don't retry earlier, wait with get_answer. In quiet hours, a pause or gaming mode " +
		"a call rings only if the user lets priority calls through. Waits for the answer like ask.",
		"inputSchema": schema(map[string]any{
			"question_id": str("Ring about this earlier question (from ask, call_me or get_answer). Leave out to call with a new question."),
			"question":    str("A new question to call with (when there's no question_id): one short line under 80 characters, shown in bold on the call screen."),
			"details":     str("Context for a new question, Markdown: what happened, what each answer does. Shown under the question."),
			"options":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": 6, "description": "Answer buttons for a new question."},
			"reason":      str("Why it can't wait, one line under 100 characters (shown on the call screen)."),
			"priority": map[string]any{"type": "boolean", "default": true,
				"description": "Ring through Silent / DND / Focus (the default). false: a normal call that Silent keeps quiet."}}, "reason")},
}

type agentMsg struct {
	ID, Kind, Title, State, Answer, AnsweredBy, Note, Call string
	Expires                                                time.Time
	quietAnswer                                            // on the answer to a post: Orbit kept it quiet (inbox only)
}

// inInbox is where a quiet agent message waits (quietAnswer.line).
const inInbox = "stored in the inbox"

func (s *mcpServer) agentPost(ctx context.Context, tool string, body map[string]any) (agentMsg, error) {
	body["agent"] = s.title("")
	st, b, err := s.orbit.call(ctx, tool, http.MethodPost, "/api/x/v1/agent/messages", body)
	var m agentMsg
	switch {
	case err != nil:
		return m, err
	case st == http.StatusNotFound:
		return m, errors.New("This Orbit is too old for agent messages. Update Orbit, then try again.")
	case st != http.StatusOK:
		return m, refusal(st, b)
	}
	return m, json.Unmarshal(b, &m)
}

// waitAnswer polls the question until it's answered, closed, or askWait passes.
func (s *mcpServer) waitAnswer(ctx context.Context, tool, id string) (string, error) {
	until := time.Now().Add(askWait)
	for {
		st, b, err := s.orbit.call(ctx, tool, http.MethodGet, "/api/x/v1/agent/messages/"+url.PathEscape(id)+"?wait=25", nil)
		if err != nil {
			return "", err
		}
		if st == http.StatusNotFound {
			return "", errors.New("The user deleted the question.")
		}
		if st != http.StatusOK {
			return "", refusal(st, b)
		}
		var m agentMsg
		if err := json.Unmarshal(b, &m); err != nil {
			return "", err
		}
		switch m.State {
		case "answered":
			by := ""
			if m.AnsweredBy != "" {
				by = " (on " + m.AnsweredBy + ")"
			}
			return fmt.Sprintf("The user answered%s: %s", by, m.Answer), nil
		case "dismissed":
			return "The user dismissed the question without answering. Don't ask again right away; continue without it or stop.", nil
		case "expired":
			return "Nobody answered before the question expired.", nil
		}
		if time.Now().After(until) {
			return fmt.Sprintf("No answer yet (the question stays open until %s). Call get_answer with id %q to keep waiting. "+
				"Only if it's important and you can't continue without the user, ring them with call_me (question_id %q).",
				m.Expires.Local().Format("15:04"), m.ID, m.ID), nil
		}
	}
}

func (s *mcpServer) agentAlert(ctx context.Context, raw json.RawMessage) (string, error) {
	var a struct{ Title, Message, Level, Devices string }
	if err := args(raw, &a); err != nil {
		return "", err
	}
	devices := cmpOr(a.Devices, "all")
	m, err := s.agentPost(ctx, "alert", map[string]any{"kind": "alert", "title": a.Title, "body": a.Message, "level": a.Level, "devices": devices})
	if err != nil {
		return "", err
	}
	if m.Quiet {
		return fmt.Sprintf("%s (id %s)", m.line(inInbox), m.ID), nil
	}
	return fmt.Sprintf("Shown on this computer (island card and notification)%s (id %s).", map[bool]string{true: " and sent to all devices"}[devices == "all"], m.ID), nil
}

func (s *mcpServer) agentAsk(ctx context.Context, raw json.RawMessage) (string, error) {
	text, _, err := s.ask(ctx, raw)
	return text, err
}

// ask is the ask tool; shown false: Orbit kept the question quiet, so the answer says that at once instead of
// waiting for someone who isn't looking.
func (s *mcpServer) ask(ctx context.Context, raw json.RawMessage) (text string, shown bool, err error) {
	var a struct {
		Question       string   `json:"question"`
		Details        string   `json:"details"`
		Options        []string `json:"options"`
		AllowText      *bool    `json:"allow_text"`
		TimeoutMinutes int      `json:"timeout_minutes"`
	}
	if err := args(raw, &a); err != nil {
		return "", false, err
	}
	if strings.TrimSpace(a.Question) == "" {
		return "", false, errors.New("question is required")
	}
	body := map[string]any{"kind": "question", "title": a.Question, "body": a.Details, "options": a.Options, "devices": "all",
		"timeout": max(a.TimeoutMinutes, 0) * 60}
	if a.TimeoutMinutes == 0 {
		body["timeout"] = 30 * 60
	}
	if a.AllowText != nil {
		body["allowText"] = *a.AllowText
	}
	m, err := s.agentPost(ctx, "ask", body)
	if err != nil {
		return "", false, err
	}
	if m.Quiet {
		return fmt.Sprintf("%s Call get_answer with id %q to wait for the answer, or go on without it.", m.line(inInbox), m.ID), false, nil
	}
	text, err = s.waitAnswer(ctx, "ask", m.ID)
	return text, true, err
}

func (s *mcpServer) agentGetAnswer(ctx context.Context, raw json.RawMessage) (string, error) {
	var a struct{ ID string }
	if err := args(raw, &a); err != nil {
		return "", err
	}
	if strings.TrimSpace(a.ID) == "" {
		return "", errors.New("id is required")
	}
	return s.waitAnswer(ctx, "get_answer", strings.TrimSpace(a.ID))
}

func (s *mcpServer) agentReport(ctx context.Context, raw json.RawMessage) (string, error) {
	var a struct{ Title, Summary, Status string }
	if err := args(raw, &a); err != nil {
		return "", err
	}
	level := map[string]string{"": "success", "success": "success", "partial": "warn", "failed": "error"}[a.Status]
	if level == "" {
		return "", errors.New(`status must be "success", "partial" or "failed"`)
	}
	m, err := s.agentPost(ctx, "report", map[string]any{"kind": "report", "title": a.Title, "body": a.Summary, "level": level, "devices": "all"})
	if err != nil {
		return "", err
	}
	quiet := ""
	if m.Quiet {
		quiet = " " + m.line(inInbox)
	}
	if m.Note != "" {
		return fmt.Sprintf("Report delivered and saved as %s in the user's Orbit notes.%s", m.Note, quiet), nil
	}
	return "Report delivered to Orbit's agent inbox." + quiet, nil
}

func (s *mcpServer) agentCallMe(ctx context.Context, raw json.RawMessage) (string, error) {
	text, _, err := s.callMe(ctx, raw)
	return text, err
}

// callMe is the call_me tool; called false: Orbit refused the call (its rules, the quiet hours, a muted agent) and
// the text says why.
func (s *mcpServer) callMe(ctx context.Context, raw json.RawMessage) (text string, called bool, err error) {
	var a struct {
		QuestionID string   `json:"question_id"`
		Question   string   `json:"question"`
		Details    string   `json:"details"`
		Options    []string `json:"options"`
		Reason     string   `json:"reason"`
		Priority   *bool    `json:"priority"`
	}
	if err := args(raw, &a); err != nil {
		return "", false, err
	}
	id := strings.TrimSpace(a.QuestionID)
	var st int
	var b []byte
	var posted agentMsg                          // a new question, as Orbit stored it (or the question a call rang about)
	priority := a.Priority == nil || *a.Priority // a priority call unless the agent asks for a normal one
	switch {
	case id == "" && strings.TrimSpace(a.Question) == "":
		return "", false, errors.New("Give question (a new question to call with) or question_id (an earlier unanswered question).")
	case id == "":
		st, b, err = s.orbit.call(ctx, "call_me", http.MethodPost, "/api/x/v1/agent/messages", map[string]any{"kind": "question",
			"agent": s.title(""), "title": a.Question, "body": a.Details, "options": a.Options, "devices": "all", "timeout": 30 * 60,
			"call": true, "priority": priority, "reason": a.Reason})
		if err == nil && st == http.StatusOK {
			if err = json.Unmarshal(b, &posted); err == nil {
				id = posted.ID
			}
		}
	default:
		st, b, err = s.orbit.call(ctx, "call_me", http.MethodPost, "/api/x/v1/agent/messages/"+url.PathEscape(id)+"/call",
			map[string]any{"priority": priority, "reason": a.Reason})
		if err == nil && st == http.StatusOK {
			_ = json.Unmarshal(b, &posted)
		}
	}
	switch {
	case err != nil:
		return "", false, err
	case st == http.StatusConflict:
		return "Not called: " + apiError(b), false, nil
	case st == http.StatusNotFound:
		return "", false, errors.New("No such question (or this Orbit is too old for calls).")
	case st == http.StatusBadRequest && strings.Contains(apiError(b), "agents can't call directly"):
		return "", false, errors.New("This Orbit is too old to call with a new question: ask first, then call_me with its question_id.")
	case st != http.StatusOK:
		return "", false, refusal(st, b)
	case posted.Quiet: // the question is stored, nothing rang
		return fmt.Sprintf("Not called. %s Call get_answer with id %q to wait for the answer, or go on without it.", posted.line(inInbox), id), false, nil
	}
	kind := "Calling the user's phones (a normal call: Silent and Do Not Disturb keep it quiet)"
	if posted.Call == "priority" {
		kind = "Priority call: the user's phones ring through Silent and Do Not Disturb"
	}
	ans, err := s.waitAnswer(ctx, "call_me", id)
	if err != nil {
		return "", false, err
	}
	return fmt.Sprintf("%s (question id %s). %s", kind, id, ans), true, nil
}
