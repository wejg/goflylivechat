package assistant

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReviewFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		content string
		status  int
		want    bool
	}{
		{`{"allow":true}`, 200, true}, {`{"allow":false}`, 200, false},
		{`{"allow":"true"}`, 200, false}, {`{"allow":true,"extra":1}`, 200, false},
		{`{"allow":true} {}`, 200, false}, {`not json`, 200, false}, {`{"allow":true}`, 503, false},
	} {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer test" {
				t.Error("missing authorization")
			}
			var input struct {
				Messages []Turn `json:"messages"`
			}
			if json.NewDecoder(r.Body).Decode(&input) != nil || len(input.Messages) != 2 {
				t.Error("unexpected review input")
			}
			parts, ok := input.Messages[1].Content.([]any)
			if !ok || len(parts) != 5 {
				t.Error("history and image missing")
			} else {
				coverage := parts[1].(map[string]any)["text"].(string)
				if !strings.Contains(coverage, "politics") || !strings.Contains(coverage, "尚未") {
					t.Error("risk category or incomplete coverage missing")
				}
				image := parts[3].(map[string]any)
				if image["type"] != "image_url" {
					t.Error("image missing")
				}
			}
			w.WriteHeader(tc.status)
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": tc.content}}}})
		}))
		old := client
		client = server.Client()
		got := (&Config{Base: server.URL, Key: "test"}).Review("测试候选回复", []any{map[string]any{"type": "text", "text": "客户：[已隐藏]"}, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/png;base64,AA=="}}}, 1, false)
		client = old
		server.Close()
		if got != tc.want {
			t.Fatalf("content %q status %d: %v", tc.content, tc.status, got)
		}
	}
}
