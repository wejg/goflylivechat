package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Config struct {
	KeyError       bool           `json:"key_error,omitempty"`
	Enabled        bool           `json:"enabled"`
	Images         bool           `json:"images"`
	Base           string         `json:"base"`
	Model          string         `json:"model"`
	Key            string         `json:"-"`
	Entries        []indexedEntry `json:"-"`
	Count          int            `json:"count"`
	KnowledgeTitle string         `json:"knowledge_title"`
}

func ValidBase(s string) bool {
	u, e := url.Parse(s)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == ""
}

// Resolve and dial the same address. An administrator-supplied URL must not reach internal services.
var client = &http.Client{
	Timeout:       25 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Transport:     &http.Transport{IdleConnTimeout: time.Minute, DialContext: dialPublic},
}

func dialPublic(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	for _, a := range ips {
		ip := a.IP
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			continue
		}
		if v := ip.To4(); v != nil && v[0] == 100 && v[1] >= 64 && v[1] <= 127 {
			continue
		}
		conn, e := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if e == nil {
			return conn, nil
		}
	}
	return nil, errors.New("no public endpoint")
}

type Turn struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}
type Decision struct {
	Action   string `json:"action"`
	Reply    string `json:"reply"`
	Evidence int    `json:"evidence"`
}

// Only match standalone questions so small talk cannot swallow a support request.
var genderQuestion = regexp.MustCompile(`^(?:请问(?:一下)?)?(?:客服)?(?:(?:你|您)?是?[男女](?:的|生|性|孩子|孩)?(?:还是|或是|或者|是|还)?[男女](?:的|生|性|孩子|孩)?|(?:你|您)是[男女](?:的|生|性|孩子|孩)?|(?:你|您)的?性别(?:是什么|是啥|是男是女)?|(?:你|您)是(?:什么|啥)性别)[吗呢呀啊嘛]?$`)
var punctuation = regexp.MustCompile(`[[:space:]，,。！!？?、～~　]+`)

func (c *Config) Ask(turns []Turn, refs []Entry, current func() bool) (Decision, string) {
	if len(turns) == 0 {
		return Decision{}, "缺少消息"
	}
	last := turns[len(turns)-1]
	question, _ := last.Content.(string)
	if question != "" {
		question = productQuestion(question)
		if question == "" {
			return redirect(), ""
		}
		normalized := punctuation.ReplaceAllString(question, "")
		if last.Role == "user" && genderQuestion.MatchString(normalized) {
			return Decision{Action: "name", Reply: "叫我小隈就好～"}, ""
		}
		last.Content = question
	}
	if c.Key == "" {
		return Decision{}, "请重新配置密钥"
	}
	source, _ := json.Marshal(refs)
	messages := []Turn{{"system", instructions + "\n参考资料：\n" + string(source)}}
	for _, turn := range turns[:len(turns)-1] {
		if text, ok := turn.Content.(string); ok && unrelated.MatchString(punctuation.ReplaceAllString(text, "")) {
			continue
		}
		messages = append(messages, turn)
	}
	messages = append(messages, last)
	payload := map[string]any{"model": c.Model, "messages": messages, "stream": false}
	reason := "接口响应异常"
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Second)
		}
		if !current() {
			return Decision{}, ""
		}
		body, err := json.Marshal(payload)
		if err != nil {
			return Decision{}, "请求格式错误"
		}
		req, e := http.NewRequest("POST", strings.TrimRight(c.Base, "/")+"/chat/completions", bytes.NewReader(body))
		if e != nil {
			return Decision{}, "接口地址无效"
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+c.Key)
		resp, e := client.Do(req)
		if e != nil {
			reason = "模型接口连接失败"
			var dns *net.DNSError
			if errors.Is(e, context.DeadlineExceeded) {
				reason = "模型接口请求超时"
			} else if errors.As(e, &dns) {
				reason = "模型域名解析失败"
			}
			continue
		}
		data, e := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		switch resp.StatusCode {
		case 401, 403:
			return Decision{}, "密钥或模型权限错误"
		case 402:
			return Decision{}, "余额不足"
		case 429:
			reason = "模型请求限流（429）"
			if bytes.Contains(data, []byte("insufficient_quota")) || bytes.Contains(data, []byte("insufficient_balance")) || bytes.Contains(data, []byte("余额不足")) {
				return Decision{}, "额度不足"
			}
			continue
		case 200:
		default:
			reason = fmt.Sprintf("模型接口返回 HTTP %d", resp.StatusCode)
			if resp.StatusCode >= 500 || resp.StatusCode == 408 {
				continue
			}
			return Decision{}, reason
		}
		var res struct {
			Choices []struct{ Message struct{ Content string } }
		}
		if e != nil {
			reason = "读取模型响应失败"
			continue
		}
		if json.Unmarshal(data, &res) != nil {
			reason = "接口返回格式不兼容"
			continue
		}
		if len(res.Choices) == 0 || strings.TrimSpace(res.Choices[0].Message.Content) == "" {
			reason = "模型未返回答复内容"
			continue
		}
		var d Decision
		raw := strings.TrimSpace(res.Choices[0].Message.Content)
		if strings.HasPrefix(raw, "```") && strings.HasSuffix(raw, "```") {
			head, rest, ok := strings.Cut(raw, "\n")
			if ok && (strings.EqualFold(strings.TrimSpace(head), "```json") || strings.TrimSpace(head) == "```") {
				raw = strings.TrimSuffix(rest, "```")
			}
		}
		// Some compatible gateways accept JSON mode only on selected models.
		if json.Unmarshal([]byte(raw), &d) != nil {
			reason = "模型答复不是约定的 JSON"
			payload["response_format"] = map[string]string{"type": "json_object"}
			continue
		}
		if d.Action == "" {
			reason = "模型未返回有效接待动作"
			payload["response_format"] = map[string]string{"type": "json_object"}
			continue
		}
		return checkReply(d, refs, question)
	}
	return Decision{}, reason
}
