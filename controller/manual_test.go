package controller_test

import (
	"goflylivechat/models"
	"net/url"
	"testing"
)

func TestManualReceptionRequiresAgent(t *testing.T) {
	f := newTransferFixture(t)
	id := f.visitor.VisitorId
	post := func(actor, value string) int {
		return f.request(t, "POST", "/ai/manual", actor, url.Values{"visitor_id": {id}, "manual": {value}}).Code
	}
	manual := func() bool { return models.FindVisitorByVistorId(id).AIState().Mode == "human" }
	if post("", "true") == 200 || manual() {
		t.Fatal("anonymous takeover")
	}
	if post(f.from.Name, "true") != 200 || !manual() {
		t.Fatal("takeover failed")
	}
	if post(f.from.Name, "") != 400 || !manual() {
		t.Fatal("empty field released manual mode")
	}
	if post(f.to.Name, "false") != 200 || manual() {
		t.Fatal("team release failed")
	}
}
