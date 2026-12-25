package assistant

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClassifyRiskStrict(t *testing.T) {
	for _, tc := range []struct {
		reply string
		ok    bool
		flags uint
	}{
		{`{"categories":[]}`, true, 0},
		{`{"categories":["politics","unknown"]}`, true, 1 | RiskUnknown},
		{`{"categories":["invented"]}`, false, 0},
		{`{"categories":null}`, false, 0},
		{`{"categories":[],"text":"leak"}`, false, 0},
		{`{"categories":[]} {}`, false, 0},
	} {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": tc.reply}}}})
		}))
		old := client
		client = server.Client()
		flags, ok := (&Config{Base: server.URL, Key: "test"}).ClassifyRisk([]any{map[string]any{"type": "text", "text": "客户：[已隐藏]"}})
		client = old
		server.Close()
		if ok != tc.ok || flags != tc.flags {
			t.Fatalf("%s: %d %v", tc.reply, flags, ok)
		}
	}
}
