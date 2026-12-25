package assistant

import (
	"errors"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Entry struct{ Question, Answer string }

type bigram [2]rune

type indexedEntry struct {
	Entry
	questionTerms, answerTerms []bigram
}

var heading = regexp.MustCompile(`^#### +([A-Z]+[0-9]+)[｜|](.+)$`)

func Parse(md string) ([]indexedEntry, error) {
	var entries []indexedEntry
	seen := map[string]bool{}
	pending := ""
	for _, line := range strings.Split(md, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") && pending != "" {
			return nil, errors.New("缺少对客答复：" + pending)
		}
		if strings.HasPrefix(line, "#### ") {
			m := heading.FindStringSubmatch(line)
			if m == nil || seen[m[1]] || strings.TrimSpace(m[2]) == "" {
				return nil, errors.New("条目编号重复或格式错误，应为 #### T01｜问题")
			}
			seen[m[1]] = true
			pending = strings.TrimSpace(m[2])
		} else if strings.HasPrefix(line, "**仅供人工回复**") {
			if pending == "" {
				return nil, errors.New("人工条目缺少问题")
			}
			pending = ""
		} else if strings.HasPrefix(line, "**可以这样回**") {
			answer := strings.TrimSpace(strings.TrimLeft(strings.TrimPrefix(line, "**可以这样回**"), "：: "))
			if pending == "" || answer == "" || len([]rune(answer)) > 2048 || strings.Contains(answer, "内部判断") {
				return nil, errors.New("对客答复格式错误")
			}
			entries = append(entries, indexedEntry{
				Entry:         Entry{pending, answer},
				questionTerms: terms(pending),
				answerTerms:   terms(answer),
			})
			pending = ""
		}
	}
	if pending != "" || len(entries) == 0 || !utf8.ValidString(md) {
		return nil, errors.New("请上传完整的 UTF-8 客服知识库，包含问题和“可以这样回”")
	}
	return entries, nil
}

var synonyms = strings.NewReplacer("苹果手机", "iphone", "苹果", "iphone", "ios", "iphone", "android", "安卓", "节点", "线路", "连不上", "连接失败", "连不起来", "连接失败", "扣钱", "扣款", "付了钱", "付款", "价钱", "多少钱", "价格", "多少钱", "没到帐", "未到账", "没到账", "未到账", "上下都是0", "双零", "上下行都是0", "双零", "0.0", "0")

func terms(s string) []bigram {
	chars := synonyms.Replace(strings.ToLower(s))
	seen := map[bigram]bool{}
	var out []bigram
	var prev rune
	for _, c := range chars {
		if !unicode.IsLetter(c) && !unicode.IsDigit(c) {
			prev = 0
			continue
		}
		if prev != 0 {
			pair := bigram{prev, c}
			if !seen[pair] {
				seen[pair] = true
				out = append(out, pair)
			}
		}
		prev = c
	}
	return out
}

var accessMention = regexp.MustCompile(`(?i)翻墙|油管|youtube|谷歌搜索|google搜索|推特|twitter`)

func Search(entries []indexedEntry, question, history string) []Entry {
	if accessQuestion.MatchString(punctuation.ReplaceAllString(question, "")) || accessMention.MatchString(question) {
		question += " 访问境外受限网站"
		if strings.Contains(question, "油管") {
			question += " YouTube"
		}
	}
	weights := map[bigram]int{}
	for _, term := range terms(history) {
		weights[term] = 1
	}
	for _, term := range terms(question) {
		weights[term] = 5
	}
	type match struct{ index, score int }
	var matches []match
	for i, e := range entries {
		score := 0
		for _, term := range e.questionTerms {
			score += 4 * weights[term]
		}
		for _, term := range e.answerTerms {
			score += weights[term]
		}
		if score >= 4 {
			matches = append(matches, match{i, score})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].score > matches[j].score })
	var out []Entry
	size := 0
	for _, m := range matches[:min(5, len(matches))] {
		e := entries[m.index].Entry
		size += len(e.Question) + len(e.Answer)
		if size > 16000 {
			break
		}
		out = append(out, e)
	}
	return out
}

var sensitive = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}|(?:订单(?:编号|号|ID)?|交易(?:编号|号|ID)|验证码|密码|口令|otp|password|token|order(?:[ _-]?id)?)\s*(?:为|是|[:：=#])?\s*[a-z0-9_@.\-!$%#*]{3,}|(?:\+?\d[ -]?){7,}|\b\d{4,6}\b|https?://[^\s]+|(?:img|attachment)\[[^\]]*\]|/(?:attachments|static/upload)/\S+`)

func Mask(s string) string { return sensitive.ReplaceAllString(s, "[已隐藏]") }

var special = regexp.MustCompile(`转人工|找人工|人工客服|人工服务|^人工$|真人客服|重复扣|扣了两次|扣了两笔|未授权扣|盗刷|(?:扣款|扣钱|扣了钱|已付|付了|买了|支付成功|付款).{0,28}(?:没到|未到|未开通|没开通|没会员|没生效|未生效|待支付|不能用|用不了|没有会员)|(?:多条|几条|所有|全部|换了|好几|多个).{0,18}(?:失败|连不上|用不了|不行|不能用|打不开|没用)|(?:双零|上下.{0,8}0).{0,20}(?:失败|连不上|打不开|用不了|加载不出)|(?:奖励|七天).{0,12}(?:没到|未到)|承诺补偿|答应.{0,6}补偿|扣了.{0,6}两次|(?:未到账|没到账).{0,12}(?:已付|扣款|扣钱)|(?:找|要|接|叫|请|换).{0,4}人工`)

func Special(s string) bool { return special.MatchString(strings.TrimSpace(s)) }
