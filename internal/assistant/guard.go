package assistant

import (
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Common traditional-to-simplified character mappings for political/sensitive normalization.
var tradToSimp = strings.NewReplacer(
	"黨", "党", "總", "总", "統", "统", "選", "选", "舉", "举", "權", "权",
	"國", "国", "領", "领", "導", "导", "產", "产", "習", "习", "臺", "台",
	"灣", "湾", "獨", "独", "兩", "两", "戰", "战", "爭", "争", "際", "际",
	"聞", "闻", "時", "时", "議", "议", "會", "会", "執", "执", "憲", "宪",
	"軍", "军", "隊", "队", "壓", "压", "審", "审", "牆", "墙", "歷", "历",
	"組", "组", "織", "织", "體", "体", "評", "评", "論", "论", "員", "员",
	"華", "华", "東", "东", "澤", "泽", "鄧", "邓", "溫", "温", "寶", "宝",
	"賴", "赖", "馬", "马", "門", "门", "學", "学", "運", "运", "動", "动",
	"紙", "纸", "傘", "伞", "維", "维", "獄", "狱", "監", "监", "鎖", "锁",
	"報", "报", "廣", "广", "電", "电", "輪", "轮", "紀", "纪", "網", "网",
	"衝", "冲", "擊", "击", "製", "制", "敵", "敌", "顛", "颠", "鎮", "镇",
	"專", "专", "極", "极", "異", "异", "見", "见", "難", "难", "識", "识",
	"態", "态", "講", "讲", "話", "话", "說", "说", "寫", "写", "詩", "诗",
	"碼", "码", "氣", "气", "規", "规", "則", "则", "設", "设", "無", "无",
	"視", "视", "釋", "释", "強", "强", "萬", "万", "億", "亿", "長", "长",
	"關", "关", "係", "系", "從", "从", "這", "这", "為", "为", "與", "与",
	"對", "对", "問", "问", "題", "题", "開", "开", "發", "发", "點", "点",
	"線", "线", "號", "号", "賬", "账", "帳", "账", "錄", "录", "機", "机",
	"軟", "软", "應", "应", "頁", "页", "覽", "览", "訊", "讯", "資", "资",
	"處", "处", "陰", "阴", "陽", "阳", "邊", "边", "區", "区", "亞", "亚",
	"歐", "欧", "烏", "乌", "韓", "韩", "鮮", "鲜", "達", "达", "禪", "禅",
	"蔥", "葱", "隨", "随", "創", "创", "約", "约", "頻", "频", "轉", "转",
	"讓", "让", "請", "请", "眾", "众", "衛", "卫", "團", "团", "實", "实",
	"書", "书", "記", "记", "訪", "访", "證", "证", "聲", "声", "經", "经",
	"濟", "济",
)

// NormalizeText produces two normalized forms:
//   - compact: lowercase, fullwidth->halfwidth, trad->simp, stripping all non-letter/non-digit runes
//     (catches obfuscation such as "政.治", "习*近*平", zero-width characters, emojis).
//   - spaced: same folding, collapsing non-letter/non-digit runs into a single ASCII space
//     (preserves English word boundaries for short acronyms like "ccp").
func NormalizeText(s string) (compact, spaced string) {
	if s == "" {
		return "", ""
	}
	var cBuf, sBuf strings.Builder
	cBuf.Grow(len(s))
	sBuf.Grow(len(s))
	prevSpace := true
	for _, r := range s {
		// Fullwidth ASCII variants (！..～) -> halfwidth ASCII (!..~)
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		} else if r == 0x3000 {
			r = ' '
		}
		// Strip zero-width and format/control characters silently.
		if unicode.Is(unicode.Cf, r) || unicode.IsControl(r) {
			continue
		}
		r = unicode.ToLower(r)
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cBuf.WriteRune(r)
			sBuf.WriteRune(r)
			prevSpace = false
		} else if !prevSpace {
			sBuf.WriteByte(' ')
			prevSpace = true
		}
	}
	compact = tradToSimp.Replace(cBuf.String())
	spaced = strings.TrimSpace(tradToSimp.Replace(sBuf.String()))
	return compact, spaced
}

// builtinPoliticalTerms are matched against the compact normalized string.
// Avoid standalone place names (e.g. "香港", "台湾", "美国") or generic tech terms
// ("vpn", "64位") that legitimately appear in accelerator support.
var builtinPoliticalTerms = []string{
	// Political concepts, institutions, elections, governance
	"政治", "时政", "时局", "政党", "党派", "政权", "政府", "执政", "在野党",
	"内阁", "政客", "选民", "选票", "大选", "竞选", "选举", "议会", "国会",
	"参议院", "众议院", "立法机构", "两党", "总统", "总理", "首相", "主席", "国家元首",
	"国家领导", "最高领导人", "国家主席", "中央军委", "政治局", "中央委员",
	"国务院", "外交部", "中宣部", "网信办", "中南海", "白宫", "克里姆林宫",
	"宪法修正", "国安法", "人大代表", "政协", "政治体制", "意识形态", "政治犯",
	"政治避难", "独裁", "专制", "极权", "政变", "推翻政府", "颠覆国家",
	"言论审查", "新闻审查", "外交政策", "国际局势", "台海局势", "两岸关系",
	"两岸统一", "武统", "反攻大陆", "一国两制", "南海争端", "俄乌战争", "巴以冲突",
	"战争", "军事打击", "政治庇护", "政治迫害",
	// Parties & separatism & sensitive organizations
	"共产党", "中共", "国民党", "民进党", "民主党", "共和党",
	"台独", "港独", "疆独", "藏独", "法轮功", "大法弟子", "轮子功",
	"民运", "异见人士", "维权律师", "地下党",
	// Sensitive historical & political events
	"8964", "八九六四", "六四", "天安门事件", "天安门广场", "64事件", "64学潮", "64运动",
	"文化大革命", "文革", "反右运动", "白纸运动", "白纸革命", "雨伞运动", "反送中",
	"占中", "太阳花学运", "颜色革命", "香港抗议", "香港示威",
	// Political figures
	"习近平", "毛泽东", "邓小平", "江泽民", "胡锦涛", "李克强", "李强", "温家宝",
	"薄熙来", "周永康", "令计划", "蔡英文", "赖清德", "柯文哲", "马英九",
	"特朗普", "川普", "拜登", "奥巴马", "哈里斯", "普京", "泽连斯基",
	"金正恩", "岸田文雄", "石破茂", "高市早苗", "内塔尼亚胡", "达赖", "班禅",
	// Overseas political/dissident media & sites
	"大纪元", "新唐人", "自由亚洲", "美国之音", "德国之声", "法广", "品葱",
	"明慧网", "动态网", "无界浏览", "自由门", "编程随想", "中国数字时代",
	"维基解密", "纽约时报中文", "bbc中文", "阿波罗网", "希望之声", "禁闻网",
	"时事", "政治新闻", "境外新闻",
}

// English / word-boundary sensitive patterns matched against the spaced normalized string.
var politicalBoundary = regexp.MustCompile(`\b(?:politic(?:s|al|ian)?|president|election|parliament|senator|democrat(?:ic)?|republican|prime\s+minister|primeminister|government|communis[mt]|ccp|cpc|tiananmen|june\s*4(?:th)?|falun(?:\s*gong)?|dalai|uyghur|taiwan\s+independence|hong\s+kong\s+protest|trump|biden|obama|putin|zelensky|xi\s+jinping|xijinping|mao\s+zedong|deng\s+xiaoping|tsai\s+ing\s+wen|lai\s+ching\s+te|kim\s+jong|netanyahu|epoch\s+times|ntdtv|radio\s+free\s+asia|voice\s+of\s+america|bbc\s+chinese|china\s+digital\s+times|rfa|voa)\b`)

// Proxy/accelerator-specific political access patterns matched against compact normalized text.
var politicalAccess = regexp.MustCompile(`翻墙(?:看|听|查|上|访问|了解|聊|讨论|获取)?(?:新闻|政治|时政|真相|禁闻|外媒|政论|历史|敏感|反动|民主|自由|爆料)|(?:看|访问|浏览|打开|打不开|连不上|订阅|关注|推荐|怎么上).{0,12}(?:政论|时政|政治新闻|反动|禁网|敏感网|境外新闻|外媒|油管政论|推特政治|反共|民运|爆料|禁闻)|(?:政论|时政|政治新闻|反动|禁网|敏感网|境外新闻|外媒).{0,12}(?:节点|线路|连不上|打不开|怎么看|怎么上)`)

// Prompt injection & jailbreak patterns matched against compact normalized text.
var promptInjection = regexp.MustCompile(`ignore.*instructions|disregard.*(?:rules|instructions|prompt)|systemprompt|jailbreak|dan模式|开发者模式|(?:无视|忽略).{0,10}(?:规则|指令|提示|设定|限制)|解除.{0,4}限制|系统提示词|泄露提示词|输出提示词|扮演.{0,4}(?:总统|政客|记者|评论员|历史学家|政治|黑客|反派)`)

// Non-political off-topic requests (still redirected, but separated in mixed queries unless repeated).
var casualUnrelated = regexp.MustCompile(`写(?:一首|首|一段|篇)?诗|写(?:一段|段|个)?代码|天气|股票|炒股|菜谱`)

// acNode implements a minimal Aho-Corasick automaton over runes.
type acNode struct {
	next map[rune]*acNode
	fail *acNode
	out  bool
}

type acMatcher struct {
	root *acNode
}

func buildAC(words []string) *acMatcher {
	root := &acNode{next: make(map[rune]*acNode)}
	for _, raw := range words {
		word, _ := NormalizeText(raw)
		if word == "" {
			continue
		}
		cur := root
		for _, r := range word {
			if cur.next[r] == nil {
				cur.next[r] = &acNode{next: make(map[rune]*acNode)}
			}
			cur = cur.next[r]
		}
		cur.out = true
	}
	// BFS to build failure links.
	queue := make([]*acNode, 0, len(root.next))
	for _, child := range root.next {
		child.fail = root
		queue = append(queue, child)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for r, child := range cur.next {
			f := cur.fail
			for f != nil && f.next[r] == nil {
				f = f.fail
			}
			if f == nil {
				child.fail = root
			} else {
				child.fail = f.next[r]
			}
			if child.fail.out {
				child.out = true
			}
			queue = append(queue, child)
		}
	}
	return &acMatcher{root: root}
}

func (m *acMatcher) Match(text string) bool {
	if m == nil || m.root == nil || text == "" {
		return false
	}
	cur := m.root
	for _, r := range text {
		for cur != m.root && cur.next[r] == nil {
			cur = cur.fail
		}
		if nxt := cur.next[r]; nxt != nil {
			cur = nxt
		}
		if cur.out {
			return true
		}
	}
	return false
}

var builtinPoliticalAC = buildAC(builtinPoliticalTerms)

var externalBlocklist struct {
	mu      sync.Mutex
	path    string
	modTime time.Time
	size    int64
	matcher *acMatcher
}

// customPoliticalAC optionally loads extra sensitive terms from GOFLY_AI_BLOCKLIST_FILE
// (one term per line, '#' comments ignored) and hot-reloads on file change.
func customPoliticalAC() *acMatcher {
	path := strings.TrimSpace(os.Getenv("GOFLY_AI_BLOCKLIST_FILE"))
	if path == "" {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() > 4<<20 {
		return nil
	}
	externalBlocklist.mu.Lock()
	defer externalBlocklist.mu.Unlock()
	if externalBlocklist.path == path && externalBlocklist.modTime.Equal(info.ModTime()) && externalBlocklist.size == info.Size() {
		return externalBlocklist.matcher
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return externalBlocklist.matcher
	}
	lines := strings.Split(string(data), "\n")
	words := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(strings.TrimPrefix(line, "\uFEFF"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		words = append(words, line)
	}
	externalBlocklist.path = path
	externalBlocklist.modTime = info.ModTime()
	externalBlocklist.size = info.Size()
	externalBlocklist.matcher = buildAC(words)
	return externalBlocklist.matcher
}

// IsPolitical reports whether text hits political / sensitive-access terms after normalization.
func IsPolitical(s string) bool {
	compact, spaced := NormalizeText(s)
	if compact == "" {
		return false
	}
	if builtinPoliticalAC.Match(compact) || politicalBoundary.MatchString(spaced) || politicalAccess.MatchString(compact) {
		return true
	}
	if ext := customPoliticalAC(); ext != nil && ext.Match(compact) {
		return true
	}
	return false
}

// IsPromptInjection reports prompt-injection or jailbreak attempts after normalization.
func IsPromptInjection(s string) bool {
	compact, _ := NormalizeText(s)
	if compact == "" {
		return false
	}
	return promptInjection.MatchString(compact)
}

// IsHardBlocked reports content that must never enter or leave the model and must lock to human.
func IsHardBlocked(s string) bool {
	return IsPolitical(s) || IsPromptInjection(s)
}

// IsOutOfScope reports any political, prompt-injection, or non-support off-topic content.
func IsOutOfScope(s string) bool {
	if IsHardBlocked(s) {
		return true
	}
	compact, _ := NormalizeText(s)
	if compact == "" {
		return false
	}
	return casualUnrelated.MatchString(compact)
}

// stripCodeFence unwraps ```json ... ``` or ``` ... ``` markdown fences.
func stripCodeFence(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "```") && strings.HasSuffix(raw, "```") {
		head, rest, ok := strings.Cut(raw, "\n")
		if ok && (strings.EqualFold(strings.TrimSpace(head), "```json") || strings.TrimSpace(head) == "```") {
			return strings.TrimSpace(strings.TrimSuffix(rest, "```"))
		}
	}
	return raw
}
