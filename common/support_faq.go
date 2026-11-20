package common

type SupportQuestion struct {
	ID       string `json:"id"`
	Question string `json:"question"`
}

var supportFAQ = []struct {
	SupportQuestion
	answer, appleAnswer, androidAnswer string
}{
	{
		SupportQuestion: SupportQuestion{"connection_failed", "连接不上怎么办？"},
		answer:          "1. 检查当前网络是否正常。\n2. 在「节点」选择另一条线路后重试。\n3. 如果仍无法连接，关闭并重新打开 App 再试。",
	},
	{
		SupportQuestion: SupportQuestion{"connection_slow", "连接速度慢怎么办？"},
		answer:          "先检查当前网络是否稳定，再到「节点」切换其他线路。也可以切换 Wi-Fi 和移动数据后重新连接。",
	},
	{
		SupportQuestion: SupportQuestion{"switch_line", "如何切换加速线路？"},
		answer:          "打开底部「节点」，选择要使用的线路。已经连接时，等待线路切换完成后再试。",
	},
	{
		SupportQuestion: SupportQuestion{"buy_membership", "如何购买会员？"},
		answer:          "打开 App 的「会员」页，选择套餐，按页面提示完成购买。",
		appleAnswer:     "打开「会员」页，选择套餐后按 Apple 的提示完成购买。已购买但会员权益未生效，可以在「会员」页点「恢复购买」。",
		androidAnswer:   "打开「会员」页，选择套餐，按页面提示完成付款。付款后可在「我的 → 订单记录」查看订单。",
	},
	{
		SupportQuestion: SupportQuestion{"renew_membership", "会员如何续费？"},
		answer:          "打开 App 的「会员」页，查看当前套餐和可用的续费方式。",
		appleAnswer:     "Apple 自动续订套餐可在 Apple 账户的「订阅」中管理。一次性套餐到期后，可以回到 App 的「会员」页重新选购。",
		androidAnswer:   "一次性套餐到期后，打开 App 的「会员」页重新选购即可。",
	},
	{
		SupportQuestion: SupportQuestion{"getting_started", "如何使用加速器？"},
		answer:          "先在「节点」选择一条线路，再回到「加速」页点击连接。首次连接时，按系统提示允许添加 VPN 配置。",
	},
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
		answer = faq.answer
		switch platform {
		case "ios", "macos":
			if faq.appleAnswer != "" {
				answer = faq.appleAnswer
			}
		case "android":
			if faq.androidAnswer != "" {
				answer = faq.androidAnswer
			}
		}
		return faq.Question, answer
	}
	return "", ""
}
