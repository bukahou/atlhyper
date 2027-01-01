package maintenance

import (
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

const (
	maxNameRunes = 64
	// MaxWindows 一共最多几条
	MaxWindows = 100
)

// Limits 填表要用的上限（随列表一起给界面）
func Limits() model.MaintenanceWindowLimits {
	return model.MaintenanceWindowLimits{MaxWindows: MaxWindows, MaxDurationMinutes: int(MaxDuration / time.Minute), MaxNameLength: maxNameRunes}
}

func invalid(field, problem string, params map[string]any, format string, args ...any) error {
	return model.NewInputProblem(model.ErrInvalidMaintenanceWindow, field, problem, params, format, args...)
}

// ParseRequest 校验输入并转成库里的一行（不含编号、创建人与时刻）。不合规 → model.ErrInvalidMaintenanceWindow，写明是哪一项
func ParseRequest(req *model.MaintenanceWindowRequest) (*database.MaintenanceWindow, error) {
	for _, f := range []struct {
		name    string
		missing bool
	}{{"name", req.Name == nil}, {"clusterId", req.ClusterID == nil}, {"namespace", req.Namespace == nil}, {"subject", req.Subject == nil},
		{"kind", req.Kind == nil}, {"enabled", req.Enabled == nil}} {
		if f.missing {
			return nil, invalid(f.name, model.ProblemRequired, nil, "缺少 %s", f.name)
		}
	}
	name := strings.TrimSpace(*req.Name)
	switch {
	case name == "":
		return nil, invalid("name", model.ProblemRequired, nil, "名称不能为空")
	case utf8.RuneCountInString(name) > maxNameRunes:
		return nil, invalid("name", model.ProblemTooLong, map[string]any{"max": maxNameRunes}, "名称不能超过 %d 个字", maxNameRunes)
	case strings.ContainsFunc(name, unicode.IsControl):
		return nil, invalid("name", model.ProblemControlChar, nil, "名称不能包含控制字符")
	}
	for _, f := range [][2]string{{"clusterId", *req.ClusterID}, {"namespace", *req.Namespace}, {"subject", *req.Subject}} {
		if err := model.CheckScopeField(model.ErrInvalidMaintenanceWindow, f[0], f[1]); err != nil {
			return nil, err
		}
	}
	w := &database.MaintenanceWindow{Name: name, ClusterID: *req.ClusterID, Namespace: *req.Namespace, Subject: *req.Subject, Kind: *req.Kind, Enabled: *req.Enabled}
	switch w.Kind {
	case database.MaintenanceOnce:
		return w, parseOnce(w, req)
	case database.MaintenanceWeekly:
		return w, parseWeekly(w, req)
	}
	return nil, invalid("kind", model.ProblemNotAllowed, nil, "kind 须为 once / weekly 之一")
}

func parseOnce(w *database.MaintenanceWindow, req *model.MaintenanceWindowRequest) error {
	if len(req.Weekdays) > 0 || req.StartTime != nil || req.DurationMinutes != nil || req.TimeZone != nil {
		return invalid("kind", model.ProblemNotForKind, nil, "一次性的只用 startsAt 与 endsAt，不能带每周的字段")
	}
	start, err := parseInstant("startsAt", req.StartsAt)
	if err != nil {
		return err
	}
	end, err := parseInstant("endsAt", req.EndsAt)
	if err != nil {
		return err
	}
	switch {
	case !end.After(start):
		return invalid("endsAt", model.ProblemNotAfterStart, nil, "结束时间须晚于开始时间")
	case end.Sub(start) > MaxDuration:
		return invalid("endsAt", model.ProblemTooFar, map[string]any{"days": int(MaxDuration / (24 * time.Hour))}, "时长不能超过 %d 分钟", int(MaxDuration/time.Minute))
	}
	w.StartsAt, w.EndsAt = &start, &end
	return nil
}

// parseInstant 库里存到秒，先截到秒再比较
func parseInstant(field string, raw *string) (time.Time, error) {
	if raw == nil {
		return time.Time{}, invalid(field, model.ProblemRequired, nil, "缺少 %s", field)
	}
	at, err := time.Parse(time.RFC3339, *raw)
	if err != nil {
		return time.Time{}, invalid(field, model.ProblemFormat, nil, "%s 须为 RFC 3339 时间", field)
	}
	return at.UTC().Truncate(time.Second), nil
}

func parseWeekly(w *database.MaintenanceWindow, req *model.MaintenanceWindowRequest) error {
	if req.StartsAt != nil || req.EndsAt != nil {
		return invalid("kind", model.ProblemNotForKind, nil, "每周的用 weekdays、startTime、durationMinutes、timeZone，不能带 startsAt 与 endsAt")
	}
	if len(req.Weekdays) == 0 {
		return invalid("weekdays", model.ProblemRequired, nil, "weekdays 至少选一天")
	}
	for _, day := range req.Weekdays {
		if day < int(time.Sunday) || day > int(time.Saturday) {
			return invalid("weekdays", model.ProblemNotAllowed, nil, "weekdays 须为 0（周日）– 6（周六）")
		}
		if slices.Contains(w.Weekdays, time.Weekday(day)) {
			return invalid("weekdays", model.ProblemDuplicate, nil, "weekdays 不能重复")
		}
		w.Weekdays = append(w.Weekdays, time.Weekday(day))
	}
	slices.Sort(w.Weekdays)
	switch {
	case req.StartTime == nil:
		return invalid("startTime", model.ProblemRequired, nil, "缺少 startTime")
	case req.DurationMinutes == nil:
		return invalid("durationMinutes", model.ProblemRequired, nil, "缺少 durationMinutes")
	case req.TimeZone == nil:
		return invalid("timeZone", model.ProblemRequired, nil, "缺少 timeZone")
	}
	if _, _, err := ParseClock(*req.StartTime); err != nil {
		return invalid("startTime", model.ProblemFormat, nil, "startTime 须为 HH:MM")
	}
	if most := int(MaxDuration / time.Minute); *req.DurationMinutes < 1 || *req.DurationMinutes > most {
		return invalid("durationMinutes", model.ProblemOutOfRange, map[string]any{"min": 1, "max": most}, "durationMinutes 须在 1–%d 之间", most)
	}
	if _, err := LoadTimeZone(*req.TimeZone); err != nil {
		return invalid("timeZone", model.ProblemFormat, nil, "timeZone 须为 IANA 时区名（如 Asia/Tokyo）")
	}
	w.StartTime, w.DurationMinutes, w.TimeZone = *req.StartTime, *req.DurationMinutes, *req.TimeZone
	return nil
}
