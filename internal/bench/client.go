// Package bench runs the standard test of spec §5: three prompts, measured from the client side
// over the OpenAI-compatible streaming API, so the numbers mean the same on every engine.
package bench

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Request is one chat request: the prompt plus the fields the recipe adds.
type Request struct {
	Prompt    string
	MaxTokens int
	Model     string         // sent only when the kit names one
	Extra     map[string]any // sampling and reasoning fields
}

// Measure is what one streamed request took.
type Measure struct {
	PromptTokens     int
	GeneratedTokens  int
	TimeToFirstToken time.Duration
	Generation       time.Duration // first to last token
	FromUsage        bool          // token counts from usage (true) or from counting chunks
	Text             string        // the answer, for the log
}

func body(r Request, stream bool) ([]byte, error) {
	b := map[string]any{}
	for k, v := range r.Extra {
		b[k] = v
	}
	b["messages"] = []map[string]string{{"role": "user", "content": r.Prompt}}
	b["max_tokens"] = r.MaxTokens
	b["stream"] = stream
	if stream {
		b["stream_options"] = map[string]any{"include_usage": true}
	}
	if r.Model != "" {
		b["model"] = r.Model
	}
	return json.Marshal(b)
}

// Warmup sends a one-token request and waits for the answer. Not measured.
func Warmup(ctx context.Context, api string, r Request) error {
	r.Prompt, r.MaxTokens = "Hi", 1
	payload, err := body(r, false)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, api+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("warm-up request: HTTP %d: %s", resp.StatusCode, short(raw))
	}
	return nil
}

type chunk struct {
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
			Reasoning        string `json:"reasoning"`
			ToolCalls        []any  `json:"tool_calls"`
		} `json:"delta"`
		Text string `json:"text"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

// Stream sends the request streamed and times it.
func Stream(ctx context.Context, api string, r Request) (*Measure, error) {
	payload, err := body(r, true)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, api+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")

	start := time.Now()
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, short(raw))
	}

	var (
		first, last time.Time
		chunks      int
		text        strings.Builder
		m           Measure
	)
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
		var c chunk
		if err := json.Unmarshal([]byte(data), &c); err != nil {
			continue
		}
		now := time.Now()
		for _, ch := range c.Choices {
			piece := ch.Delta.Content + ch.Delta.ReasoningContent + ch.Delta.Reasoning + ch.Text
			if piece == "" && len(ch.Delta.ToolCalls) == 0 {
				continue
			}
			if first.IsZero() {
				first = now
			}
			last = now
			chunks++
			text.WriteString(piece)
		}
		if c.Usage != nil && c.Usage.CompletionTokens > 0 {
			m.PromptTokens = c.Usage.PromptTokens
			m.GeneratedTokens = c.Usage.CompletionTokens
			m.FromUsage = true
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if first.IsZero() {
		return nil, fmt.Errorf("the engine streamed no tokens")
	}
	if !m.FromUsage {
		m.GeneratedTokens = chunks
	}
	m.TimeToFirstToken = first.Sub(start)
	m.Generation = last.Sub(first)
	m.Text = text.String()
	return &m, nil
}

func short(raw []byte) string {
	s := strings.TrimSpace(string(raw))
	if len(s) > 400 {
		s = s[:400] + "…"
	}
	return s
}
