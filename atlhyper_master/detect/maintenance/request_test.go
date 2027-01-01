package maintenance

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

const (
	weeklyBody = `{"name":" 每周重启 ","clusterId":"","namespace":"","subject":"","kind":"weekly","weekdays":[3,1],"startTime":"07:00","durationMinutes":20,"timeZone":"Asia/Tokyo","enabled":true}`
	onceBody   = `{"name":"换硬盘","clusterId":"c1","namespace":"shop","subject":"shop/deployment/web","kind":"once","startsAt":"2026-01-05T10:00:00.7+09:00","endsAt":"2026-01-06T10:00:00+09:00","enabled":false}`
)

func parseBody(t *testing.T, body string) (*database.MaintenanceWindow, error) {
	t.Helper()
	var req model.MaintenanceWindowRequest
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatalf("%v：%s", err, body)
	}
	return ParseRequest(&req)
}

func TestParseRequest(t *testing.T) {
	w, err := parseBody(t, weeklyBody)
	if err != nil || w.Name != "每周重启" || w.Kind != database.MaintenanceWeekly || len(w.Weekdays) != 2 || w.Weekdays[0] != 1 || w.StartTime != "07:00" ||
		w.DurationMinutes != 20 || w.TimeZone != "Asia/Tokyo" || !w.Enabled || w.StartsAt != nil {
		t.Errorf("每周的：%+v, %v", w, err)
	}
	w, err = parseBody(t, onceBody)
	if err != nil || !w.StartsAt.Equal(instant(t, "2026-01-05T01:00:00Z")) || !w.EndsAt.Equal(instant(t, "2026-01-06T01:00:00Z")) || w.Enabled ||
		w.ClusterID != "c1" || w.Namespace != "shop" || w.Subject != "shop/deployment/web" || len(w.Weekdays) != 0 {
		t.Errorf("一次性的，正好 24 小时可以：%+v, %v", w, err)
	}
}

func TestParseRequest_Rejects(t *testing.T) {
	long := strings.Repeat("长", maxNameRunes+1)
	for _, c := range []struct{ name, body, old, new, mentions string }{
		{"没给名字", weeklyBody, `"name":" 每周重启 ",`, ``, "name"},
		{"名字是空格", weeklyBody, `" 每周重启 "`, `"  "`, "名称"},
		{"名字太长", weeklyBody, `" 每周重启 "`, `"` + long + `"`, "64"},
		{"名字带控制字符", weeklyBody, `" 每周重启 "`, `"a\u0000b"`, "控制字符"},
		{"没给集群：不当成全部", weeklyBody, `"clusterId":"",`, ``, "clusterId"},
		{"没给命名空间：不当成全部", weeklyBody, `"namespace":"",`, ``, "namespace"},
		{"没给对象：不当成全部", weeklyBody, `"subject":"",`, ``, "subject"},
		{"对象太长", weeklyBody, `"subject":""`, `"subject":"` + strings.Repeat("a", 254) + `"`, "subject"},
		{"没给开关：不当成停用", weeklyBody, `,"enabled":true`, ``, "enabled"},
		{"没给种类", weeklyBody, `"kind":"weekly",`, ``, "kind"},
		{"别的种类", weeklyBody, `"weekly"`, `"monthly"`, "kind"},
		{"一天都没选", weeklyBody, `[3,1]`, `[]`, "至少选一天"},
		{"没有这一天", weeklyBody, `[3,1]`, `[7]`, "weekdays"},
		{"星期几重复", weeklyBody, `[3,1]`, `[1,1]`, "重复"},
		{"没给几点", weeklyBody, `"startTime":"07:00",`, ``, "startTime"},
		{"几点写错", weeklyBody, `"07:00"`, `"7:00"`, "startTime"},
		{"没有 24 点", weeklyBody, `"07:00"`, `"24:00"`, "startTime"},
		{"没给多长", weeklyBody, `"durationMinutes":20,`, ``, "durationMinutes"},
		{"时长为 0", weeklyBody, `"durationMinutes":20`, `"durationMinutes":0`, "1–1440"},
		{"超过 24 小时", weeklyBody, `"durationMinutes":20`, `"durationMinutes":1441`, "1–1440"},
		{"没给时区", weeklyBody, `"timeZone":"Asia/Tokyo",`, ``, "timeZone"},
		{"时区为空", weeklyBody, `"Asia/Tokyo"`, `""`, "timeZone"},
		{"跟着机器的时区", weeklyBody, `"Asia/Tokyo"`, `"Local"`, "timeZone"},
		{"时区认不出", weeklyBody, `"Asia/Tokyo"`, `"Mars/Olympus"`, "timeZone"},
		{"每周的带了起止", weeklyBody, `"enabled":true`, `"enabled":true,"startsAt":"2026-01-05T10:00:00Z"`, "startsAt"},
		{"一次性的没给开始", onceBody, `"startsAt":"2026-01-05T10:00:00.7+09:00",`, ``, "startsAt"},
		{"一次性的没给结束", onceBody, `"endsAt":"2026-01-06T10:00:00+09:00",`, ``, "endsAt"},
		{"不是时刻", onceBody, `2026-01-06T10:00:00+09:00`, `明天`, "endsAt"},
		{"结束等于开始（存到秒）", onceBody, `2026-01-06T10:00:00+09:00`, `2026-01-05T10:00:00.9+09:00`, "晚于开始"},
		{"一次性的超过 24 小时", onceBody, `2026-01-06T10:00:00+09:00`, `2026-01-06T10:00:01+09:00`, "1440"},
		{"一次性的带了每周的字段", onceBody, `"enabled":false`, `"enabled":false,"timeZone":"Asia/Tokyo"`, "每周"},
	} {
		body := strings.Replace(c.body, c.old, c.new, 1)
		if body == c.body {
			t.Fatalf("%s：没改到", c.name)
		}
		_, err := parseBody(t, body)
		if !errors.Is(err, model.ErrInvalidMaintenanceWindow) || !strings.Contains(err.Error(), c.mentions) {
			t.Errorf("%s：要拒绝并写明是哪一项（%s），得到 %v", c.name, c.mentions, err)
		}
	}
}
