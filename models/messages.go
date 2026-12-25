package models

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/jinzhu/gorm"
)

const FAQReplyKeyPrefix = "faq-reply:"

var ErrFAQPaused = errors.New("FAQ paused")
var ErrMessageConflict = errors.New("client message id belongs to another conversation")
var ErrFAQMessageConflict = errors.New("FAQ message key or conversation conflict")

type Message struct {
	Model
	KefuId          string  `json:"kefu_id"`
	VisitorId       string  `json:"visitor_id"`
	Content         string  `json:"content"`
	MesType         string  `json:"mes_type"`
	Status          string  `json:"status"`
	ClientMessageID *string `json:"-" gorm:"column:client_message_id"`
	AutoReplyType   string  `json:"-"`
}
type MessageKefu struct {
	Model
	ClientMessageID *string `json:"client_message_id,omitempty" gorm:"column:client_message_id"`
	KefuId          string  `json:"kefu_id"`
	VisitorId       string  `json:"visitor_id"`
	Content         string  `json:"content"`
	MesType         string  `json:"mes_type"`
	Status          string  `json:"status"`
	VisitorName     string  `json:"visitor_name"`
	VisitorAvator   string  `json:"visitor_avator"`
	KefuName        string  `json:"kefu_name"`
	KefuAvator      string  `json:"kefu_avator"`
	CreateTime      string  `json:"create_time"`
	AutoReplyType   string  `json:"auto_reply_type,omitempty"`
}

func FindMessageParticipants(visitorID, agentName string) (Visitor, User, error) {
	var v Visitor
	var u User
	err := DB.Raw(`
		SELECT v.id,v.visitor_id,v.to_id,v.name,v.avator,v.extra,v.ai_mode,v.ai_until,
		       u.id,u.name,u.nickname,u.avator
		FROM visitor v JOIN user u ON u.name=?
		WHERE v.visitor_id=? AND v.deleted_at IS NULL AND u.deleted_at IS NULL`,
		agentName, visitorID).Row().Scan(
		&v.ID, &v.VisitorId, &v.ToId, &v.Name, &v.Avator, &v.Extra, &v.AIMode, &v.AIUntil,
		&u.ID, &u.Name, &u.Nickname, &u.Avator)
	return v, u, err
}

func CreateMessage(kefuID string, visitorID string, content string, mesType string, clientMessageID ...string) (uint, error) {
	id, _, err := SaveMessage(kefuID, visitorID, content, mesType, clientMessageID...)
	return id, err
}

// SaveMessage reports whether this request inserted the row and should publish it.
func SaveMessage(kefuID, visitorID, content, mesType string, clientMessageID ...string) (uint, bool, error) {
	return createMessage(kefuID, visitorID, content, mesType, "", 0, clientMessageID...)
}

func CreateAutoReply(kefuID, visitorID, content, replyType string, visitorMessageID uint) (uint, error) {
	if replyType != "offline" && replyType != "keyword" {
		return 0, fmt.Errorf("invalid auto reply type")
	}
	id, _, err := createMessage(kefuID, visitorID, content, "kefu", replyType, visitorMessageID)
	return id, err
}

func faqReplyKey(visitorID, clientID string, messageID uint) string {
	source := fmt.Sprintf("%s:%d:%s", visitorID, messageID, clientID)
	return fmt.Sprintf("%s%x", FAQReplyKeyPrefix, sha256.Sum256([]byte(source)))
}

// CreateFAQExchange commits both messages before replying, so refreshing or
// retrying after a network failure cannot leave an incomplete exchange.
func CreateFAQExchange(kefuID, visitorID, question, answer, clientID string) (uint, Message, bool, error) {
	var reply Message
	tx := DB.Begin()
	if tx.Error != nil {
		return 0, reply, false, tx.Error
	}
	defer tx.Rollback()
	var visitor Visitor
	if err := tx.Set("gorm:query_option", "FOR UPDATE").Where("visitor_id=?", visitorID).First(&visitor).Error; err != nil {
		return 0, reply, false, err
	}
	if visitor.ToId != kefuID {
		return 0, reply, false, ErrFAQMessageConflict
	}
	var message Message
	err := tx.Where("client_message_id=?", clientID).First(&message).Error
	if err == nil {
		if !message.Matches(kefuID, visitorID, "visitor") || message.Content != question {
			return 0, reply, false, ErrFAQMessageConflict
		}
		err = tx.Where("client_message_id=? AND visitor_id=? AND auto_reply_type=?", faqReplyKey(visitorID, *message.ClientMessageID, message.ID), visitorID, "faq").First(&reply).Error
		if gorm.IsRecordNotFoundError(err) {
			err = ErrFAQMessageConflict
		}
		return message.ID, reply, false, err
	}
	if !gorm.IsRecordNotFoundError(err) {
		return 0, reply, false, err
	}
	if s := visitor.AIState(); s.Mode == "human" {
		return 0, reply, false, ErrFAQPaused
	}
	message = Message{KefuId: kefuID, VisitorId: visitorID, Content: question, MesType: "visitor", Status: "unread", ClientMessageID: &clientID}
	if err := tx.Create(&message).Error; err != nil {
		if isDuplicateErr(err) {
			err = ErrFAQMessageConflict
		}
		return 0, reply, false, err
	}
	replyKey := faqReplyKey(visitorID, clientID, message.ID)
	reply = Message{KefuId: kefuID, VisitorId: visitorID, Content: answer, MesType: "kefu", Status: "unread", ClientMessageID: &replyKey, AutoReplyType: "faq"}
	if err := tx.Create(&reply).Error; err != nil {
		return 0, reply, false, err
	}
	if err := updatePreview(tx, visitor.ID, answer, nil); err != nil {
		return 0, reply, false, err
	}
	if err := tx.Commit().Error; err != nil {
		return 0, reply, false, err
	}
	return message.ID, reply, true, nil
}

func createMessage(kefuID, visitorID, content, mesType, autoReplyType string, visitorMessageID uint, clientMessageID ...string) (uint, bool, error) {
	tx := DB.Begin()
	if tx.Error != nil {
		return 0, false, tx.Error
	}
	defer tx.Rollback()
	// Serialize both directions before assigning message IDs and updating the preview.
	var visitor Visitor
	if err := tx.Set("gorm:query_option", "FOR UPDATE").Select("id,to_id,ai_mode,ai_reason,ai_until").Where("visitor_id=?", visitorID).First(&visitor).Error; err != nil {
		return 0, false, err
	}
	if autoReplyType != "" && (visitor.ToId != kefuID || AIEnabled() || visitor.AIState().Mode == "human") {
		return 0, false, nil
	}
	if autoReplyType == "offline" {
		var last Message
		err := tx.Where("visitor_id=? AND mes_type=? AND auto_reply_type NOT IN (?)", visitorID, "kefu", []string{"keyword", "faq"}).Order("id DESC").First(&last).Error
		if err != nil && err != gorm.ErrRecordNotFound {
			return 0, false, err
		}
		if err == nil && (last.AutoReplyType == "offline" || last.ID > visitorMessageID) {
			return 0, false, nil
		}
	}
	msg := Message{KefuId: kefuID, VisitorId: visitorID, Content: content, MesType: mesType, Status: "unread", AutoReplyType: autoReplyType}
	if len(clientMessageID) > 0 && clientMessageID[0] != "" {
		msg.ClientMessageID = &clientMessageID[0]
	}
	if err := tx.Create(&msg).Error; err != nil {
		if msg.ClientMessageID == nil || !isDuplicateErr(err) {
			return 0, false, err
		}
		// A competing request may have committed after the HTTP preflight lookup.
		tx.Rollback()
		existing, found, lookupErr := FindMessageByClientID(*msg.ClientMessageID)
		if lookupErr != nil {
			return 0, false, lookupErr
		}
		if !found {
			return 0, false, err
		}
		if !existing.Matches(kefuID, visitorID, mesType) {
			return 0, false, ErrMessageConflict
		}
		return existing.ID, false, nil
	}
	var state map[string]any
	if mesType == "kefu" && (AIEnabled() || visitor.AIMode != "") && autoReplyType == "" {
		state = aiStateColumns("manual", "")
	}
	if mesType == "kefu" {
		if err := queueAppPush(tx, &msg); err != nil {
			return 0, false, err
		}
	}
	if err := updatePreview(tx, visitor.ID, content, state); err != nil {
		return 0, false, err
	}
	if err := tx.Commit().Error; err != nil {
		return 0, false, err
	}
	return msg.ID, true, nil
}

func (m Message) Matches(agent, visitor, kind string) bool {
	return m.KefuId == agent && m.VisitorId == visitor && m.MesType == kind
}

func updatePreview(tx *gorm.DB, id uint, content string, state map[string]any) error {
	// Legacy visitor.last_message is utf8mb3 VARCHAR(500). The message keeps the full utf8mb4 text.
	preview := []rune(content)
	if len(preview) > 500 {
		preview = preview[:500]
	}
	for i, r := range preview {
		if r > 0xffff {
			preview[i] = '…'
		}
	}
	if state == nil {
		state = map[string]any{}
	}
	state["last_message"] = string(preview)
	return tx.Model(&Visitor{}).Where("id=?", id).Updates(state).Error
}

func FindMessageByClientID(clientMessageID string) (Message, bool, error) {
	if clientMessageID == "" {
		return Message{}, false, nil
	}
	var message Message
	err := DB.Where("client_message_id=?", clientMessageID).First(&message).Error
	if err == gorm.ErrRecordNotFound {
		return Message{}, false, nil
	}
	return message, err == nil, err
}

func FindMessageByVisitorId(visitor_id string) []Message {
	var messages []Message
	DB.Where("visitor_id=?", visitor_id).Order("id asc").Find(&messages)
	return messages
}

// ReadMessageByVisitorId 只确认到已展示的消息ID，保留更晚到达的消息。
func ReadMessageByVisitorId(visitorID, mesType string, lastMessageID uint) (bool, error) {
	result := DB.Model(&Message{}).
		Where("visitor_id=? AND mes_type=? AND status=? AND id<=?", visitorID, mesType, "unread", lastMessageID).
		Update("status", "read")
	return result.RowsAffected > 0, result.Error
}

func FindUnreadMessageNumByVisitorId(visitorID, mesType string) (uint, error) {
	var count uint
	err := DB.Model(&Message{}).Where("visitor_id=? AND mes_type=? AND status=?", visitorID, mesType, "unread").Count(&count).Error
	return count, err
}

type VisitorUnread struct {
	VisitorId     string
	Unread        uint
	LastMessageID uint
}

var legacyVisitorID bool

func FindKefuUnreadMessages() ([]VisitorUnread, error) {
	var counts []VisitorUnread
	// Convert only the grouped IDs so the legacy visitor index remains usable.
	indexHint := ""
	if legacyVisitorID {
		indexHint = " AND visitor.visitor_id=CONVERT(totals.visitor_id USING utf8)"
	}
	err := DB.Raw(`
		SELECT totals.visitor_id, totals.unread, totals.last_message_id
		FROM (
			SELECT visitor_id, COUNT(*) AS unread, MAX(id) AS last_message_id
			FROM message WHERE mes_type='visitor' AND status='unread' AND deleted_at IS NULL
			GROUP BY visitor_id
		) AS totals
		JOIN visitor ON visitor.visitor_id=totals.visitor_id` + indexHint + `
		WHERE visitor.deleted_at IS NULL`).Scan(&counts).Error
	return counts, err
}

func ReadKefuMessages(lastMessageID uint) error {
	visitors := DB.Table("visitor").Select("visitor_id").Where("deleted_at IS NULL").SubQuery()
	return DB.Model(&Message{}).
		Where("visitor_id IN (?) AND mes_type=? AND status=? AND id<=?", visitors, "visitor", "unread", lastMessageID).
		Update("status", "read").Error
}

// 查询最后一条消息
func FindLastMessage(visitorIDs []string) ([]Message, error) {
	var messages []Message
	if len(visitorIDs) == 0 {
		return messages, nil
	}
	// Seek the newest live message per online visitor instead of grouping their entire history.
	err := DB.Raw(`
		SELECT m.visitor_id, m.id, m.content
		FROM visitor v JOIN message m ON m.id=(
			SELECT id FROM message WHERE visitor_id=v.visitor_id AND deleted_at IS NULL
			ORDER BY id DESC LIMIT 1
		)
		WHERE v.visitor_id IN (?) AND v.deleted_at IS NULL`, visitorIDs).Scan(&messages).Error
	return messages, err
}

// 查询最后一条消息
func FindLastMessageByVisitorId(visitorId string) Message {
	var m Message
	DB.Select("id,content").Where("visitor_id=?", visitorId).Order("id desc").First(&m)
	return m
}
func FindMessageByWhere(query interface{}, args ...interface{}) []MessageKefu {
	var messages []MessageKefu
	DB.Table("message").Where(query, args...).Select("message.*,visitor.avator visitor_avator,visitor.name visitor_name,user.avator kefu_avator,user.nickname kefu_name").Joins("left join user on message.kefu_id=user.name").Joins("left join visitor on visitor.visitor_id=message.visitor_id").Order("message.id asc").Find(&messages)
	return messages
}

// 查询条数
func CountMessage(query interface{}, args ...interface{}) uint {
	var count uint
	DB.Model(&Message{}).Where(query, args...).Count(&count)
	return count
}

// 分页查询
func FindMessageByPage(visitorID string, page, pagesize uint, newer bool, cursor uint) ([]*MessageKefu, error) {
	if page == 0 {
		page = 1
	}
	if pagesize == 0 {
		pagesize = 10
	}
	offset := (page - 1) * pagesize
	order, boundary := "message.id desc", "message.id < ?"
	if newer {
		order, boundary = "message.id asc", "message.id > ?"
	}
	db := DB.Table("message").Where("message.visitor_id = ?", visitorID)
	if cursor != 0 {
		db = db.Where(boundary, cursor)
	}
	// Bind the same ID on both tables so legacy utf8/utf8mb4 schemas can use the visitor index.
	var messages []*MessageKefu
	err := db.Select("message.*,visitor.avator visitor_avator,visitor.name visitor_name,user.avator kefu_avator,user.nickname kefu_name").
		Joins("left join user on message.kefu_id=user.name").
		Joins("left join visitor on visitor.visitor_id=?", visitorID).
		Offset(offset).Limit(pagesize).Order(order).Find(&messages).Error
	for _, mes := range messages {
		mes.CreateTime = mes.CreatedAt.UTC().Format(time.RFC3339)
	}
	return messages, err
}
