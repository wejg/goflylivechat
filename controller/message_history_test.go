package controller_test

import (
	"fmt"
	"net/url"
	"testing"
	"time"

	"goflylivechat/models"
)

func TestHistoryMessageTimeIncludesTimezone(t *testing.T) {
	f := newTransferFixture(t)
	created := time.Date(2026, 10, 26, 17, 42, 22, 0, time.UTC)
	m := models.Message{Model: models.Model{CreatedAt: created}, VisitorId: f.visitor.VisitorId, KefuId: f.from.Name, MesType: "kefu", Content: "timezone regression", Status: "read"}
	if err := models.DB.Create(&m).Error; err != nil {
		t.Fatal(err)
	}
	response := f.request(t, "GET", "/2/messagesPages?"+url.Values{"visitor_id": {f.visitor.VisitorId}}.Encode(), f.from.Name, nil)
	if response.Code != 200 || len(response.Result.List) != 1 {
		t.Fatalf("history response: %+v", response)
	}
	value := response.Result.List[0].CreateTime
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil || !parsed.Equal(created) {
		t.Fatalf("message time %q must preserve instant %s: %v", value, created, err)
	}
}

func TestHistoryCursorDoesNotRepeatOrSkipOlderMessagesAfterNewMessagesArrive(t *testing.T) {
	f := newTransferFixture(t)
	messages := make([]models.Message, 20)
	for i := range messages[:15] {
		messages[i] = models.Message{VisitorId: f.visitor.VisitorId, KefuId: f.from.Name, MesType: "visitor", Content: fmt.Sprint(i), Status: "read"}
		if err := models.DB.Create(&messages[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	first := f.request(t, "GET", "/2/messagesPages?"+url.Values{"visitor_id": {f.visitor.VisitorId}, "pagesize": {"5"}}.Encode(), f.from.Name, nil)
	if first.Code != 200 || first.Result.Count != 15 || len(first.Result.List) != 5 || first.Result.List[0].ID != messages[14].ID || first.Result.List[4].ID != messages[10].ID {
		t.Fatalf("initial history: %+v", first)
	}
	for i := 15; i < len(messages); i++ {
		messages[i] = models.Message{VisitorId: f.visitor.VisitorId, KefuId: f.from.Name, MesType: "kefu", Content: fmt.Sprint(i), Status: "read"}
		if err := models.DB.Create(&messages[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range []struct {
		page, before string
		newest       int
	}{
		{"2", fmt.Sprint(first.Result.List[4].ID), 9},
		{"77", fmt.Sprint(messages[5].ID), 4},
	} {
		response := f.request(t, "GET", "/2/messagesPages?"+url.Values{"visitor_id": {f.visitor.VisitorId}, "pagesize": {"5"}, "page": {item.page}, "before_id": {item.before}}.Encode(), f.from.Name, nil)
		if response.Code != 200 || response.Result.Count != 20 || fmt.Sprint(response.Result.Page) != item.page || len(response.Result.List) != 5 {
			t.Fatalf("cursor history: %+v", response)
		}
		for i, message := range response.Result.List {
			if message.ID != messages[item.newest-i].ID {
				t.Errorf("cursor=%s row=%d got=%d want=%d", item.before, i, message.ID, messages[item.newest-i].ID)
			}
		}
	}
	legacy := f.request(t, "GET", "/2/messagesPages?"+url.Values{"visitor_id": {f.visitor.VisitorId}, "pagesize": {"5"}, "page": {"2"}}.Encode(), f.from.Name, nil)
	if legacy.Code != 200 || len(legacy.Result.List) != 5 || legacy.Result.List[0].ID != messages[14].ID || legacy.Result.List[4].ID != messages[10].ID {
		t.Fatalf("legacy offset page changed: %+v", legacy)
	}
}

func TestHistoryCursorRejectsInvalidIDs(t *testing.T) {
	f := newTransferFixture(t)
	for _, cursor := range []string{"", "0", "-1", "oops", "1.5", "4294967296"} {
		response := f.request(t, "GET", "/2/messagesPages?"+url.Values{"visitor_id": {f.visitor.VisitorId}, "before_id": {cursor}}.Encode(), f.from.Name, nil)
		if response.Code != 400 {
			t.Errorf("cursor %q accepted: %+v", cursor, response)
		}
	}
}

func TestHistoryAfterCursorReturnsNextMessagesInAscendingOrder(t *testing.T) {
	f := newTransferFixture(t)
	var ids []uint
	for i := 0; i < 8; i++ {
		m := models.Message{VisitorId: f.visitor.VisitorId, KefuId: f.from.Name, MesType: "kefu", Content: fmt.Sprint(i), Status: "read"}
		if err := models.DB.Create(&m).Error; err != nil {
			t.Fatal(err)
		}
		ids = append(ids, m.ID)
	}
	result := f.request(t, "GET", "/2/messagesPages?"+url.Values{"visitor_id": {f.visitor.VisitorId}, "after_id": {fmt.Sprint(ids[2])}, "pagesize": {"3"}, "page": {"99"}}.Encode(), f.from.Name, nil)
	if result.Code != 200 || len(result.Result.List) != 3 {
		t.Fatalf("after cursor: %+v", result)
	}
	for i, m := range result.Result.List {
		if m.ID != ids[i+3] {
			t.Fatalf("row %d got %d want %d", i, m.ID, ids[i+3])
		}
	}
	for _, params := range []url.Values{
		{"after_id": {"0"}}, {"after_id": {""}}, {"after_id": {"-1"}}, {"after_id": {"oops"}}, {"after_id": {"4294967296"}}, {"after_id": {"1"}, "before_id": {"2"}},
	} {
		params.Set("visitor_id", f.visitor.VisitorId)
		r := f.request(t, "GET", "/2/messagesPages?"+params.Encode(), f.from.Name, nil)
		if r.Code != 400 {
			t.Fatalf("accepted invalid cursor %v: %+v", params, r)
		}
	}
}

func TestAgentBurstRetryAndHistoryWithoutTotal(t *testing.T) {
	f := newTransferFixture(t)
	send := func(i int) transferResponse {
		return f.request(t, "POST", "/kefu/message", f.from.Name, url.Values{
			"to_id": {f.visitor.VisitorId}, "content": {fmt.Sprint(i)},
			"client_message_id": {fmt.Sprintf("%s-%d", f.visitor.VisitorId, i)},
		})
	}
	var ids []uint
	for i := 0; i < 5; i++ {
		r := send(i)
		if r.Code != 200 || r.Result.MessageID == 0 {
			t.Fatal(r)
		}
		ids = append(ids, r.Result.MessageID)
	}
	if send(5).Code != 400 || send(0).Result.MessageID != ids[0] {
		t.Fatal("burst limit or idempotent retry failed")
	}
	path := "/2/messagesPages?visitor_id=" + f.visitor.VisitorId
	for _, suffix := range []string{"&skip_count=1", ""} {
		r := f.request(t, "GET", path+suffix, f.from.Name, nil)
		want := uint(5)
		if suffix != "" {
			want = 0
		}
		if r.Code != 200 || len(r.Result.List) != 5 || r.Result.Count != want {
			t.Fatal(r)
		}
		for i, m := range r.Result.List {
			if m.ID != ids[4-i] || m.Content != fmt.Sprint(4-i) || m.VisitorName != f.visitor.Name || m.KefuName != f.from.Nickname || m.ClientMessageID == nil || *m.ClientMessageID != fmt.Sprintf("%s-%d", f.visitor.VisitorId, 4-i) {
				t.Fatalf("history mismatch: %+v", m)
			}
		}
	}
}
