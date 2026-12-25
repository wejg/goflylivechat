package ws

import (
	"encoding/base64"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"goflylivechat/common"
	"goflylivechat/internal/assistant"
	"goflylivechat/models"
)

func sendAIState(u *User, s models.AIState) {
	mode := ""
	if s.Mode == "human" {
		mode = "human"
	} else if models.AIEnabled() {
		mode = "ai"
	}
	_ = WriteJSON(u, TypeMessage{Type: "aiState", Data: mode})
}

func NotifyAIEnabled(enabled bool) {
	for _, u := range ClientList.Snapshot() {
		_ = WriteJSON(u, TypeMessage{Type: "aiEnabled", Data: enabled})
	}
}

func PublishAIState(id string) {
	v := models.FindVisitorByVistorId(id)
	if v.ID == 0 {
		return
	}
	s := v.AIState()
	if u, ok := ClientList.Get(id); ok && u != nil {
		sendAIState(u, s)
	}
	data, _ := json.Marshal(TypeMessage{Type: "aiState", Data: map[string]any{"id": id, "state": s}})
	BroadcastKefu(data, "")
}

var imageRef = regexp.MustCompile(`^img\[/attachments/([a-zA-Z0-9-]+)\]$`)

func imageData(id, content string, mid uint) string {
	m := imageRef.FindStringSubmatch(content)
	var up models.PrivateUpload
	q := models.DB.Where("visitor_id=? AND ai_allowed=1", id)
	// An upload can precede takeover even if the message was sent during it.
	if mid != 0 {
		q = q.Where("NOT EXISTS (SELECT 1 FROM visitor WHERE visitor_id=? AND ai_after_id>=?)", id, mid)
	}
	if m != nil && common.AppChatEnabled() {
		q = q.Where("id=?", m[1])
	} else if !common.AppChatEnabled() && strings.HasPrefix(content, "img[/static/upload/") && strings.HasSuffix(content, "]") {
		q = q.Where("path=?", content[5:len(content)-1])
	} else {
		return ""
	}
	if q.First(&up).Error != nil {
		return ""
	}
	data, err := os.ReadFile(up.Path)
	if err != nil || len(data) > 10<<20 {
		return ""
	}
	mime := http.DetectContentType(data)
	switch mime {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
	}
	return ""
}

// reviewHistory sends a bounded recent window while retaining the triggering message.
func reviewHistory(id string, mid uint, images bool) ([]any, bool) {
	const maxMessages = 50
	const maxBytes = 20 << 20
	var history []models.Message
	if err := models.DB.Where("visitor_id=? AND id<=?", id, mid).Order("id desc").Limit(maxMessages + 1).Find(&history).Error; err != nil || len(history) == 0 || history[0].ID != mid {
		return nil, false
	}
	truncated := len(history) > maxMessages
	if truncated {
		history = history[:maxMessages]
	}
	grouped := make([][]any, 0, len(history))
	size := 0
	for _, m := range history {
		if !strings.Contains(m.Content, "img[") && !strings.Contains(m.Content, "attachment[") {
			size += len(assistant.Mask(m.Content))
		}
	}
	if size > maxBytes {
		return nil, false
	}
	for i, m := range history {
		role := "客户"
		if m.MesType == "kefu" {
			role = "客服"
		}
		var parts []any
		switch {
		case strings.HasPrefix(m.Content, "img["):
			data := ""
			if images {
				data = imageData(id, m.Content, m.ID)
			}
			if data == "" || size+len(data) > maxBytes {
				if i == 0 {
					return nil, false
				}
				parts = []any{map[string]any{"type": "text", "text": role + "：历史图片未送审，不能推断图片内容。"}}
			} else {
				size += len(data)
				parts = []any{map[string]any{"type": "text", "text": role + "发送的图片："}, map[string]any{"type": "image_url", "image_url": map[string]string{"url": data}}}
			}
		case strings.Contains(m.Content, "img[") || strings.Contains(m.Content, "attachment["):
			if i == 0 {
				return nil, false
			}
			parts = []any{map[string]any{"type": "text", "text": role + "：历史附件未送审，不能推断附件内容。"}}
		default:
			text := assistant.Mask(m.Content)
			parts = []any{map[string]any{"type": "text", "text": role + "：" + text}}
		}
		grouped = append(grouped, parts)
	}
	var parts []any
	if truncated {
		parts = append(parts, map[string]any{"type": "text", "text": "以下为最近的对话，更早的消息未送审。"})
	}
	for i := len(grouped) - 1; i >= 0; i-- {
		parts = append(parts, grouped[i]...)
	}
	return parts, true
}

func prepareAI(cfg *assistant.Config, list []models.Message) ([]assistant.Turn, []assistant.Entry, string) {
	var turns []assistant.Turn
	var history strings.Builder
	// Include at most one recent screenshot with a follow-up, within the same exchange.
	previous := -1
	if cfg.Images && !stringsContainAttachment(list[0].Content) {
		for i := 1; i < len(list) && i <= 3; i++ {
			m := list[i]
			if list[0].CreatedAt.Sub(m.CreatedAt) > 10*time.Minute {
				break
			}
			if m.MesType == "visitor" && strings.HasPrefix(m.Content, "img[") {
				previous = i
				break
			}
		}
	}
	for i := len(list) - 1; i >= 0; i-- {
		m := list[i]
		role := "user"
		if m.MesType == "kefu" {
			role = "assistant"
		}
		text := assistant.Mask(m.Content)
		if strings.HasPrefix(m.Content, "attachment[") || strings.HasPrefix(m.Content, "img[") {
			if i != 0 && i != previous {
				continue
			}
			if !cfg.Images {
				return nil, nil, "附件需人工查看"
			}
			url := imageData(m.VisitorId, m.Content, m.ID)
			if url == "" {
				if i != 0 {
					continue
				}
				return nil, nil, "附件需人工查看"
			}
			turns = append(turns, assistant.Turn{Role: role, Content: []any{map[string]any{"type": "image_url", "image_url": map[string]string{"url": url}}}})
			continue
		}
		if i != 0 && role == "user" {
			history.WriteString(text + "\n")
		}
		turns = append(turns, assistant.Turn{Role: role, Content: text})
	}
	refs := assistant.Search(cfg.Entries, assistant.Mask(list[0].Content), history.String())
	return turns, refs, ""
}

var aiSlots = make(chan struct{}, 12)

func AIReply(v models.Visitor, k models.User, mid uint, cfg *assistant.Config) {
	id := v.VisitorId
	time.Sleep(350 * time.Millisecond)
	list, ok := models.AIHistory(id, mid)
	if !ok {
		return
	}
	if !models.FindVisitorByVistorId(id).CanReply(mid) {
		PublishAIState(id)
		return
	}
	if models.AI() != cfg {
		cfg = models.AI()
		if cfg == nil || !cfg.Enabled {
			return
		}
	}
	ScheduleRisk(id, cfg)
	var d assistant.Decision
	var reason string
	select {
	case aiSlots <- struct{}{}:
		defer func() { <-aiSlots }()
		turns, refs, why := prepareAI(cfg, list)
		reason = why
		if reason == "" {
			d, reason = cfg.Ask(turns, refs, func() bool {
				if models.AI() != cfg {
					return false
				}
				current := models.FindVisitorByVistorId(id)
				if !current.CanReply(mid) {
					return false
				}
				_, latest := models.AIHistory(id, mid)
				return latest
			})
			if reason == "" && d.Reply != "" && d.Action != "redirect" && d.Action != "name" {
				current := func() bool {
					if models.AI() != cfg || !models.FindVisitorByVistorId(id).CanReply(mid) {
						return false
					}
					_, latest := models.AIHistory(id, mid)
					return latest
				}
				if !current() {
					return
				}
				history, ok := reviewHistory(id, mid, cfg.Images)
				flags, complete := models.PeekRisk(id, mid)
				if !ok || !cfg.Review(d.Reply, history, flags, complete) {
					d.Reply = "这边暂时无法回答这个问题，您可以继续咨询隈影的使用问题。"
					reason = "回复审核未通过或不可用"
				}
			}
		}
	default:
		reason = "回复服务繁忙"
	}
	if reason != "" && reason != "回复审核未通过或不可用" {
		d.Reply = "刚才没处理成功，麻烦稍后再发一次。"
		switch {
		case reason == "缺少知识库依据" || reason == "答复需审核":
			d.Reply = "这个还得核实一下，暂时没法给您准信。"
		case reason == "附件需人工查看":
			d.Reply = "这个附件暂时打不开，能打字说一下吗？"
		}
	}
	if reason == "" && (d.Action == "agent" || d.Action == "human" || assistant.Special(list[0].Content)) {
		reason = "客户问题需关注"
	}
	replyID, err := models.FinishAI(v, mid, cfg, d, reason)
	if err != nil {
		log.Print("AI decision could not be saved")
		return
	}
	if replyID != 0 {
		VisitorMessage(id, d.Reply, k, replyID)
		KefuMessage(id, d.Reply, k, replyID, "", "ai")
	}
	PublishAIState(id)
}
