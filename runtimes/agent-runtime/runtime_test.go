package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type hooks struct{ calls, records int }

func (h *hooks) Before(context.Context) error                 { h.calls++; return nil }
func (h *hooks) Record(context.Context, []byte, Usage) error  { h.records++; return nil }
func (h *hooks) Tool(context.Context, Call) ([]string, error) { panic("unexpected tool") }

func TestGuards(t *testing.T) {
	c := Config{BaseURL: "http://127.0.0.1", Model: "test", Protocol: "responses", Currency: "USD", MaxOutput: 10, MaxTurns: 2, InputPrice: 2, OutputPrice: 3, Bound: func(string, []byte) (int64, error) { return 5, nil }, Key: func(context.Context) (string, error) { panic("unexpected key access") }}
	j := Job{Attempt: "a", Instruction: "guide", Input: []byte("{}"), Currency: "USD", Tokens: 100, Cost: 12}
	h := &hooks{}
	for _, want := range []error{ErrBudget, ErrBudget, ErrConfig} {
		_, err := c.Run(t.Context(), j, h)
		if !errors.Is(err, want) || h.calls != 0 {
			t.Fatal(err)
		}
		if j.Cost == 12 {
			j.Cost = 100
			j.Tokens = 5
		} else {
			j.Tokens = 100
			j.Tools = []string{"modify"}
		}
	}
	for _, raw := range []string{`{}`, `{"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":1}}`, `{"usage":{"input_tokens":9223372036854775807,"output_tokens":0,"total_tokens":9223372036854775807}}`} {
		if _, err := c.meter([]byte(raw), false); err != ErrUnknown {
			t.Fatal(err)
		}
	}
}

func TestBoundedHTTP(t *testing.T) {
	for _, mode := range []string{"cap", "redirect", "interrupt", "timeout", "unauthorized", "truncated"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(b), `"max_output_tokens":2`) {
					t.Error("output cap")
				}
				item := `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"{}"}]}`
				status := "completed"
				switch mode {
				case "timeout":
					<-r.Context().Done()
					return
				case "interrupt":
					cancel()
					<-r.Context().Done()
					return
				case "redirect":
					http.Redirect(w, r, "/forbidden", 307)
					return
				case "unauthorized":
					item = `{"type":"function_call","call_id":"call","name":"modify","arguments":"{}"}`
				case "truncated":
					status = "incomplete"
				}
				fmt.Fprintf(w, `{"status":%q,"output":[%s],"usage":{"input_tokens":5,"output_tokens":2,"total_tokens":7}}`, status, item)
			}))
			defer server.Close()
			c := Config{BaseURL: server.URL, Model: "test", Protocol: "responses", Currency: "USD", MaxOutput: 10, MaxTurns: 2, InputPrice: 2, OutputPrice: 3, Bound: func(string, []byte) (int64, error) { return 5, nil }, Key: func(context.Context) (string, error) { return "synthetic", nil }}
			j := Job{Attempt: "a", Instruction: "guide", Input: []byte("{}"), Currency: "USD", Tokens: 100, Cost: 16}
			h := &hooks{}
			if mode == "timeout" {
				var stop context.CancelFunc
				ctx, stop = context.WithTimeout(ctx, 150*time.Millisecond)
				defer stop()
			}
			_, err := c.Run(ctx, j, h)
			want := map[string]error{"redirect": ErrUnknown, "interrupt": ErrUnknown, "timeout": ErrUnknown, "unauthorized": ErrProtocol, "truncated": ErrProtocol}[mode]
			if err != want || h.calls != 1 || want != ErrUnknown && h.records != 1 {
				t.Fatal(err, h)
			}
		})
	}
}

func TestImageProjection(t *testing.T) {
	for _, protocol := range []string{"chat_completions", "responses"} {
		checked := false
		c := Config{BaseURL: "http://127.0.0.1", Model: "test", Protocol: protocol, Currency: "USD", MaxOutput: 2, MaxTurns: 1, Capabilities: []string{"image", "structured"}, Key: func(context.Context) (string, error) { panic("key") }}
		c.Bound = func(_ string, body []byte) (int64, error) {
			checked = true
			want := `"type":"input_image"`
			if protocol == "chat_completions" {
				want = `"type":"image_url"`
			}
			for _, field := range []string{want, "data:image/png;base64,", "json_object"} {
				if !strings.Contains(string(body), field) {
					t.Fatal(field)
				}
			}
			return 5, nil
		}
		_, err := c.Run(t.Context(), Job{Attempt: "a", Currency: "USD", Input: []byte("{}"), Instruction: "guide", Required: []string{"image", "structured"}, Images: [][]byte{[]byte("\x89PNG\r\n\x1a\n")}}, &hooks{})
		if !checked || err != ErrBudget {
			t.Fatal(err)
		}
	}
}
