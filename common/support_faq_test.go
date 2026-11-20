package common

import (
	"strings"
	"testing"
)

func TestSupportFAQUsesPlatformWithoutChangingTheQuestion(t *testing.T) {
	questions := SupportQuestions()
	seen := make(map[string]bool, len(questions))
	if len(questions) != 6 {
		t.Fatalf("got %d visible questions", len(questions))
	}
	for _, entry := range questions {
		question, answer := SupportFAQ(entry.ID, "unknown")
		if entry.ID == "refund" || seen[entry.ID] || question != entry.Question || answer == "" {
			t.Fatalf("invalid FAQ entry: %+v", entry)
		}
		seen[entry.ID] = true
	}
	for platform, keyword := range map[string]string{"ios": "Apple", "macos": "Apple", "android": "一次性", "unknown": "可用的续费方式"} {
		question, answer := SupportFAQ("renew_membership", platform)
		if question != "会员如何续费？" || !strings.Contains(answer, keyword) || strings.Contains(answer, "支付宝") {
			t.Errorf("platform %s returned %q: %q", platform, question, answer)
		}
	}
}
