package common

import "time"

const ServiceHoursMessage = "很抱歉，现在是人工客服的休息时间。您可以先留言，我们会在服务时间内回复您。人工客服每天北京时间 10:00–18:00 在线。"

var serviceLocation = time.FixedZone("Asia/Shanghai", 8*60*60)

func IsServiceTime(now time.Time) bool {
	hour := now.In(serviceLocation).Hour()
	return hour >= 10 && hour < 18
}
