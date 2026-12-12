package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSendKeepsHistoryAndRecipe(t *testing.T) {
	var got []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		got = append(got, b)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"hm\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Hello\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	s := &Session{API: srv.URL, Request: map[string]any{"temperature": 0.7}}
	var out strings.Builder
	for _, msg := range []string{"hi", "again"} {
		if err := s.Send(context.Background(), msg, &out, Styles{}); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(out.String(), "Thinking...\nhm\n...done thinking.\n\nHello") {
		t.Errorf("output %q", out.String())
	}
	if got[0]["temperature"] != 0.7 {
		t.Error("the recipe's fields were not sent")
	}
	if msgs := got[1]["messages"].([]any); len(msgs) != 3 {
		t.Errorf("second request has %d messages, want 3 (user, assistant, user)", len(msgs))
	}
}
