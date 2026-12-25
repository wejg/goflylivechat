package common

type SupportQuestion struct {
	ID       string `json:"id"`
	Question string `json:"question"`
}

type SupportCatalogItem struct {
	SupportQuestion
	Category      string `json:"category"`
	Answer        string `json:"answer"`
	AppleAnswer   string `json:"apple_answer,omitempty"`
	AndroidAnswer string `json:"android_answer,omitempty"`
}

var supportFAQ = []SupportCatalogItem{
	{
		SupportQuestion: SupportQuestion{"connection_failed", "连接不上怎么办？"},
		Category:        "连接",
		Answer:          "很抱歉，连接问题给您添麻烦了。方便的话，请您按下面的步骤试一下，已经试过的可以跳过。\n1. 请先确认当前网络能正常上网。\n2. 在「节点」里换一条线路，再试着连接。\n3. 如果还是连不上，请关闭并重新打开 App 后再试。",
	},
	{
		SupportQuestion: SupportQuestion{"connection_slow", "连接速度慢怎么办？"},
		Category:        "速度",
		Answer:          "很抱歉，速度慢影响您使用了。方便的话，您可以先换用 Wi-Fi 或移动数据重新连接，看看速度有没有改善。如果还是慢，可以在「节点」里换一条线路试试。",
	},
	{
		SupportQuestion: SupportQuestion{"switch_line", "如何切换加速线路？"},
		Category:        "线路",
		Answer:          "您可以点开底部的「节点」，选一条合适的线路。如果已经连接了，麻烦您稍等一下，等线路切换完成后再试。",
	},
	{
		SupportQuestion: SupportQuestion{"buy_membership", "如何购买会员？"},
		Category:        "会员",
		Answer:          "感谢您的支持！您可以打开 App 的「会员」页，选择适合您的套餐，再按页面提示完成购买。",
		AppleAnswer:     "感谢您的支持！您可以在「会员」页选好套餐，再按 Apple 的提示完成购买。如果您已经购买但权益还没生效，请先别重复付款，可以在「会员」页点「恢复购买」。",
		AndroidAnswer:   "感谢您的支持！您可以在「会员」页选好套餐，再按页面提示完成付款。付款后，您可以在「我的 → 订单记录」查看订单。",
	},
	{
		SupportQuestion: SupportQuestion{"renew_membership", "会员如何续费？"},
		Category:        "会员",
		Answer:          "谢谢您愿意继续使用隈影！您可以在 App 的「会员」页查看当前套餐和可用的续费方式。",
		AppleAnswer:     "谢谢您愿意继续使用隈影！如果您用的是 Apple 自动续订套餐，可以在 Apple 账户的「订阅」中管理。一次性套餐到期后，您可以回到 App 的「会员」页重新选购。",
		AndroidAnswer:   "感谢您的支持！一次性套餐到期后，您可以打开 App 的「会员」页重新选购。",
	},
	{
		SupportQuestion: SupportQuestion{"getting_started", "如何使用加速器？"},
		Category:        "入门",
		Answer:          "您好，您可以先在「节点」里选一条线路，再回到「加速」页点连接。第一次连接时，麻烦您按系统提示允许添加 VPN 配置。",
	},
}

func SupportCatalog() []SupportCatalogItem {
	items := make([]SupportCatalogItem, len(supportFAQ))
	copy(items, supportFAQ)
	return items
}

func SupportQuestions() []SupportQuestion {
	questions := make([]SupportQuestion, 0, len(supportFAQ))
	for _, faq := range supportFAQ {
		questions = append(questions, faq.SupportQuestion)
	}
	return questions
}

func SupportFAQ(id, platform string) (question, answer string) {
	for _, faq := range supportFAQ {
		if faq.ID != id {
			continue
		}
		answer = faq.Answer
		switch platform {
		case "ios", "macos":
			if faq.AppleAnswer != "" {
				answer = faq.AppleAnswer
			}
		case "android":
			if faq.AndroidAnswer != "" {
				answer = faq.AndroidAnswer
			}
		}
		return faq.Question, answer
	}
	return "", ""
}
