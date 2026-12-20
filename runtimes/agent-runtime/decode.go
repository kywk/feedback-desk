package runtime

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

func decode(raw []byte, chat bool) (json.RawMessage, []Call, []object, error) {
	var r struct {
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct {
				Role, Content, Refusal string
				Tools                  []struct {
					ID, Type string
					Function struct{ Name, Arguments string }
				} `json:"tool_calls"`
			}
		}
		Status string
		Output []struct {
			Type, Status, Name, Arguments, Role string
			CallID                              string `json:"call_id"`
			Content                             []struct{ Type, Text string }
		}
	}
	invalid := func() (json.RawMessage, []Call, []object, error) { return nil, nil, nil, ErrProtocol }
	if !utf8.Valid(raw) || json.Unmarshal(raw, &r) != nil {
		return invalid()
	}
	var calls []Call
	var items []object
	var text string
	if chat {
		if len(r.Choices) != 1 {
			return invalid()
		}
		m := r.Choices[0].Message
		if m.Role != "assistant" || m.Refusal != "" {
			return invalid()
		}
		text = m.Content
		reason := r.Choices[0].Finish
		if len(m.Tools) == 0 && reason != "stop" || len(m.Tools) > 0 && reason != "tool_calls" {
			return invalid()
		}
		var tools []object
		for _, t := range m.Tools {
			if t.Type != "function" {
				return invalid()
			}
			calls = append(calls, Call{t.ID, t.Function.Name, t.Function.Arguments})
			tools = append(tools, object{"type": "function", "id": t.ID, "function": object{"name": t.Function.Name, "arguments": t.Function.Arguments}})
		}
		items = append(items, object{"role": "assistant", "content": text, "tool_calls": tools})
	} else {
		if r.Status != "completed" {
			return invalid()
		}
		for _, o := range r.Output {
			if o.Status != "" && o.Status != "completed" {
				return invalid()
			}
			switch o.Type {
			case "message":
				if o.Role != "assistant" || len(o.Content) != 1 || o.Content[0].Type != "output_text" || text != "" {
					return invalid()
				}
				text = o.Content[0].Text
				items = append(items, object{"role": "assistant", "content": text})
			case "function_call":
				calls = append(calls, Call{o.CallID, o.Name, o.Arguments})
				items = append(items, object{"type": "function_call", "call_id": o.CallID, "name": o.Name, "arguments": o.Arguments})
			case "reasoning": // Never forward private reasoning.
			default:
				return invalid()
			}
		}
	}
	if len(calls) > 0 {
		return nil, calls, items, nil
	}
	if !strings.HasPrefix(strings.TrimSpace(text), "{") || !json.Valid([]byte(text)) {
		return invalid()
	}
	return json.RawMessage(text), nil, nil, nil
}
