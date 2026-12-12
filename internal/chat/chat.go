// Package chat is the conversation omk run opens in the terminal: one command, and the model
// answers. It talks to the engine's OpenAI-compatible API with the kit's recipe, as any app would.
package chat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Session is one conversation with a running engine.
type Session struct {
	API     string         // the engine's API, ending in /v1
	Model   string         // the model name to send, "" when the engine needs none
	Request map[string]any // the recipe's fields, sent with every request (spec §2.6)

	history []map[string]string
}

// Styles says how the parts of an answer are shown. The model's reasoning is shown as Ollama shows
// it: between "Thinking..." and "...done thinking.", in the Thinking style; with Hide, only
// "Thinking..." while it lasts, cleared when the answer starts.
type Styles struct {
	Thinking func(string) string // may be nil
	Hide     bool
}

// Send adds the user's message, streams the answer to out and keeps it in the history. Reasoning,
// when the engine streams it apart from the answer, is written with Styles.Thinking.
func (s *Session) Send(ctx context.Context, text string, out io.Writer, st Styles) error {
	messages := append(append([]map[string]string{}, s.history...), map[string]string{"role": "user", "content": text})
	body := map[string]any{}
	for k, v := range s.Request {
		body[k] = v
	}
	body["messages"] = messages
	body["stream"] = true
	if s.Model != "" {
		body["model"] = s.Model
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.API+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("the engine answered HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	thinking := false
	var answer strings.Builder
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var c struct {
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					Reasoning        string `json:"reasoning"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(data), &c) != nil {
			continue
		}
		for _, ch := range c.Choices {
			if r := ch.Delta.ReasoningContent + ch.Delta.Reasoning; r != "" {
				if !thinking {
					thinking = true
					fmt.Fprint(out, style(st.Thinking, "Thinking..."))
					if !st.Hide {
						fmt.Fprint(out, "\n")
					}
				}
				if !st.Hide {
					fmt.Fprint(out, style(st.Thinking, r))
				}
			}
			if ch.Delta.Content != "" {
				if thinking {
					if st.Hide {
						fmt.Fprint(out, "\r\033[K")
					} else {
						fmt.Fprint(out, style(st.Thinking, "\n...done thinking.")+"\n\n")
					}
					thinking = false
				}
				answer.WriteString(ch.Delta.Content)
				fmt.Fprint(out, ch.Delta.Content)
			}
		}
	}
	fmt.Fprintln(out)
	if err := sc.Err(); err != nil {
		return err
	}
	s.history = append(messages, map[string]string{"role": "assistant", "content": answer.String()})
	return nil
}

// Clear forgets the conversation.
func (s *Session) Clear() { s.history = nil }

func style(f func(string) string, s string) string {
	if f == nil {
		return s
	}
	return f(s)
}
