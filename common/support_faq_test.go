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

func TestSupportCatalogMatchesPlatformFAQAnswers(t *testing.T) {
	catalog := SupportCatalog()
	if len(catalog) != 6 {
		t.Fatalf("got %d catalog items", len(catalog))
	}
	for _, item := range catalog {
		if item.ID == "" || item.Category == "" || item.Question == "" || item.Answer == "" {
			t.Fatalf("incomplete catalog item: %+v", item)
		}
		_, def := SupportFAQ(item.ID, "unknown")
		if def != item.Answer {
			t.Fatalf("catalog default answer mismatch for %s", item.ID)
		}
		if item.AppleAnswer != "" {
			_, apple := SupportFAQ(item.ID, "ios")
			if apple != item.AppleAnswer {
				t.Fatalf("catalog apple answer mismatch for %s", item.ID)
			}
		}
		if item.AndroidAnswer != "" {
			_, android := SupportFAQ(item.ID, "android")
			if android != item.AndroidAnswer {
				t.Fatalf("catalog android answer mismatch for %s", item.ID)
			}
		}
	}
}
