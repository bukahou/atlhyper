package maintenance

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

func instant(t *testing.T, text string) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, text)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func weekly(zone, start string, minutes int, days ...time.Weekday) *database.MaintenanceWindow {
	return &database.MaintenanceWindow{ID: 1, Name: "每周重启", Kind: database.MaintenanceWeekly, Weekdays: days, StartTime: start,
		DurationMinutes: minutes, TimeZone: zone, Enabled: true}
}

func once(t *testing.T, from, to string) *database.MaintenanceWindow {
	start, end := instant(t, from), instant(t, to)
	return &database.MaintenanceWindow{ID: 1, Name: "换硬盘", Kind: database.MaintenanceOnce, StartsAt: &start, EndsAt: &end, Enabled: true}
}

var everyDay = []time.Weekday{0, 1, 2, 3, 4, 5, 6}

func TestStatus(t *testing.T) {
	monday := weekly("Asia/Tokyo", "07:00", 20, time.Monday) // 2026-01-05 是周一
	disabled := weekly("Asia/Tokyo", "07:00", 20, time.Monday)
	disabled.Enabled = false
	sundayNight := weekly("Asia/Tokyo", "23:50", 30, time.Sunday)
	cases := []struct {
		name     string
		window   *database.MaintenanceWindow
		at       string
		state    string
		from, to string // 这一次或下一次；空 = 没有
	}{
		{"每周：开始前一秒", monday, "2026-01-05T06:59:59+09:00", StateUpcoming, "2026-01-05T07:00:00+09:00", "2026-01-05T07:20:00+09:00"},
		{"每周：开始那一刻算在里面", monday, "2026-01-05T07:00:00+09:00", StateActive, "2026-01-05T07:00:00+09:00", "2026-01-05T07:20:00+09:00"},
		{"每周：结束前一秒", monday, "2026-01-05T07:19:59+09:00", StateActive, "2026-01-05T07:00:00+09:00", "2026-01-05T07:20:00+09:00"},
		{"每周：结束那一刻已不在里面，等下一周", monday, "2026-01-05T07:20:00+09:00", StateUpcoming, "2026-01-12T07:00:00+09:00", "2026-01-12T07:20:00+09:00"},
		{"每周：同一时刻、别的星期", monday, "2026-01-06T07:05:00+09:00", StateUpcoming, "2026-01-12T07:00:00+09:00", "2026-01-12T07:20:00+09:00"},
		{"每周：UTC 还是周日，当地已是周一", monday, "2026-01-04T22:05:00Z", StateActive, "2026-01-05T07:00:00+09:00", "2026-01-05T07:20:00+09:00"},
		{"跨午夜：周日的一次，周一 00:05 还在里面", sundayNight, "2026-01-05T00:05:00+09:00", StateActive, "2026-01-04T23:50:00+09:00", "2026-01-05T00:20:00+09:00"},
		{"跨午夜：周一自己的 23:55 不在里面", sundayNight, "2026-01-05T23:55:00+09:00", StateUpcoming, "2026-01-11T23:50:00+09:00", "2026-01-12T00:20:00+09:00"},
		{"几天连着、每次满 24 小时：交接那一刻算后一次", weekly("Asia/Tokyo", "07:00", 1440, time.Monday, time.Tuesday), "2026-01-06T07:00:00+09:00", StateActive, "2026-01-06T07:00:00+09:00", "2026-01-07T07:00:00+09:00"},
		{"满 24 小时：第二天结束前", weekly("Asia/Tokyo", "07:00", 1440, time.Monday), "2026-01-06T06:59:59+09:00", StateActive, "2026-01-05T07:00:00+09:00", "2026-01-06T07:00:00+09:00"},
		{"停用", disabled, "2026-01-05T07:05:00+09:00", StateDisabled, "", ""},
		{"一次性：还没到", once(t, "2026-01-05T10:00:00Z", "2026-01-05T12:00:00Z"), "2026-01-05T09:00:00Z", StateUpcoming, "2026-01-05T10:00:00Z", "2026-01-05T12:00:00Z"},
		{"一次性：正在进行", once(t, "2026-01-05T10:00:00Z", "2026-01-05T12:00:00Z"), "2026-01-05T11:00:00Z", StateActive, "2026-01-05T10:00:00Z", "2026-01-05T12:00:00Z"},
		{"一次性：结束那一刻", once(t, "2026-01-05T10:00:00Z", "2026-01-05T12:00:00Z"), "2026-01-05T12:00:00Z", StateEnded, "", ""},
		// 纽约 2026-03-08 02:00 拨快到 03:00：02:30 不存在，按拨快之前的时差算（即 03:30 EDT）
		{"换夏令时：不存在的时刻顺延", weekly("America/New_York", "02:30", 60, time.Sunday), "2026-03-08T07:30:00Z", StateActive, "2026-03-08T07:30:00Z", "2026-03-08T08:30:00Z"},
		{"换夏令时：不存在的时刻，顺延之前还没开始", weekly("America/New_York", "02:30", 60, time.Sunday), "2026-03-08T07:29:59Z", StateUpcoming, "2026-03-08T07:30:00Z", "2026-03-08T08:30:00Z"},
		// 纽约 2026-11-01 02:00 拨慢到 01:00：01:30 出现两次，取第一次（EDT，05:30Z）
		{"换夏令时：出现两次的取第一次", weekly("America/New_York", "01:30", 20, time.Sunday), "2026-11-01T05:35:00Z", StateActive, "2026-11-01T05:30:00Z", "2026-11-01T05:50:00Z"},
		{"换夏令时：第二次出现时不算", weekly("America/New_York", "01:30", 20, time.Sunday), "2026-11-01T06:35:00Z", StateUpcoming, "2026-11-08T06:30:00Z", "2026-11-08T06:50:00Z"},
		{"换夏令时前后，当地时刻不变", weekly("America/New_York", "07:00", 20, time.Monday), "2026-03-09T11:05:00Z", StateActive, "2026-03-09T11:00:00Z", "2026-03-09T11:20:00Z"},
		{"换夏令时之前的那一周", weekly("America/New_York", "07:00", 20, time.Monday), "2026-03-02T12:05:00Z", StateActive, "2026-03-02T12:00:00Z", "2026-03-02T12:20:00Z"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			state, got, err := Status(c.window, instant(t, c.at))
			if err != nil || state != c.state {
				t.Fatalf("状态 %q（%v），要 %q", state, err, c.state)
			}
			if c.from == "" {
				if got != nil {
					t.Errorf("不该给起止，得到 %v", got)
				}
				return
			}
			if got == nil || !got.StartsAt.Equal(instant(t, c.from)) || !got.EndsAt.Equal(instant(t, c.to)) {
				t.Errorf("起止 %v，要 %s – %s", got, c.from, c.to)
			}
		})
	}
}

// 一条写坏的时段（时区名认不出、时刻不对、种类认不出）给错误，⛔ 不当成没有
func TestStatus_Broken(t *testing.T) {
	for name, w := range map[string]*database.MaintenanceWindow{
		"时区名认不出":  weekly("Mars/Olympus", "07:00", 20, time.Monday),
		"没有时区":    weekly("", "07:00", 20, time.Monday),
		"跟着机器的时区": weekly("Local", "07:00", 20, time.Monday),
		"时刻不对":    weekly("Asia/Tokyo", "7:00", 20, time.Monday),
		"种类认不出":   {Kind: "monthly", Enabled: true},
		"没有起止":    {Kind: database.MaintenanceOnce, Enabled: true},
	} {
		if state, _, err := Status(w, instant(t, "2026-01-05T07:05:00+09:00")); err == nil {
			t.Errorf("%s：要给错误，得到 %q", name, state)
		}
	}
}

func TestCovering(t *testing.T) {
	const cluster = "c1"
	web := Target{ClusterID: cluster, Namespace: "shop", Subject: "shop/ingress/web"}
	window := func(id int64, minutes int, set func(*database.MaintenanceWindow)) *database.MaintenanceWindow {
		w := weekly("Asia/Tokyo", "07:00", minutes, time.Monday)
		w.ID = id
		if set != nil {
			set(w)
		}
		return w
	}
	const in, now = "2026-01-05T07:02:00+09:00", "2026-01-05T07:03:00+09:00"
	broken := window(9, 20, func(w *database.MaintenanceWindow) { w.TimeZone = "Mars/Olympus" })
	cases := []struct {
		name       string
		windows    []*database.MaintenanceWindow
		target     Target
		since, now string
		want       int64 // 0 = 没盖住
		wantErr    bool
	}{
		{"时段里出的问题", []*database.MaintenanceWindow{window(1, 20, nil)}, web, in, now, 1, false},
		{"开始前一秒就出了问题的不算，即使现在在时段里", []*database.MaintenanceWindow{window(1, 20, nil)}, web, "2026-01-05T06:59:59+09:00", now, 0, false},
		{"时段里出的问题，现在已过结束时刻", []*database.MaintenanceWindow{window(1, 20, nil)}, web, in, "2026-01-05T07:20:00+09:00", 0, false},
		{"上一周那一次里出的问题，这一周还在", []*database.MaintenanceWindow{window(1, 20, nil)}, web, "2025-12-29T07:02:00+09:00", now, 0, false},
		{"集群不对", []*database.MaintenanceWindow{window(1, 20, func(w *database.MaintenanceWindow) { w.ClusterID = "c2" })}, web, in, now, 0, false},
		{"命名空间不对", []*database.MaintenanceWindow{window(1, 20, func(w *database.MaintenanceWindow) { w.Namespace = "pay" })}, web, in, now, 0, false},
		{"主体对得上", []*database.MaintenanceWindow{window(1, 20, func(w *database.MaintenanceWindow) { w.Subject = web.Subject })}, web, in, now, 1, false},
		{"主体不是前缀匹配", []*database.MaintenanceWindow{window(1, 20, func(w *database.MaintenanceWindow) { w.Subject = "shop/ingress/we" })}, web, in, now, 0, false},
		{"不带环境的服务键盖住各环境", []*database.MaintenanceWindow{window(1, 20, func(w *database.MaintenanceWindow) { w.Subject = "shop/service/checkout" })},
			Target{cluster, "shop", "shop/service/checkout@prod"}, in, now, 1, false},
		{"整个集群失联：只限定集群的盖得住", []*database.MaintenanceWindow{window(1, 20, func(w *database.MaintenanceWindow) { w.ClusterID = cluster })}, Target{ClusterID: cluster}, in, now, 1, false},
		{"整个集群失联：限定了命名空间的盖不住", []*database.MaintenanceWindow{window(1, 20, func(w *database.MaintenanceWindow) { w.Namespace = "shop" })}, Target{ClusterID: cluster}, in, now, 0, false},
		{"停用的不算", []*database.MaintenanceWindow{window(1, 20, func(w *database.MaintenanceWindow) { w.Enabled = false })}, web, in, now, 0, false},
		{"几条都盖住：取结束最晚的", []*database.MaintenanceWindow{window(1, 20, nil), window(3, 60, nil), window(4, 30, nil)}, web, in, now, 3, false},
		{"结束一样晚：取编号最小的，不随顺序变", []*database.MaintenanceWindow{window(5, 20, nil), window(2, 20, nil), window(3, 20, nil)}, web, in, now, 2, false},
		{"有一条算不出来，不挡别的", []*database.MaintenanceWindow{broken, window(2, 20, nil)}, web, in, now, 2, false},
		{"都没盖住时把算不出来的带出去", []*database.MaintenanceWindow{broken}, web, in, now, 0, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Covering(c.windows, c.target, instant(t, c.since), instant(t, c.now))
			if (err != nil) != c.wantErr {
				t.Fatalf("错误 %v", err)
			}
			switch {
			case c.want == 0 && got != nil:
				t.Errorf("不该盖住，得到 %d", got.Window.ID)
			case c.want != 0 && (got == nil || got.Window.ID != c.want):
				t.Errorf("要第 %d 条，得到 %+v", c.want, got)
			}
		})
	}
}

// 天天设满 24 小时、当天只有 23 小时：前后两次重叠一小时。重叠里问，只在前一次里开始的问题照样盖得住
func TestCovering_OverlappingDays(t *testing.T) {
	w := weekly("America/New_York", "01:00", 1440, everyDay...)
	// 2026-03-08 01:00 EST（06:00Z）起的一次到 03-09 06:00Z；03-09 01:00 EDT（05:00Z）已经开始下一次
	now := instant(t, "2026-03-09T05:30:00Z")
	early, err := Covering([]*database.MaintenanceWindow{w}, Target{}, instant(t, "2026-03-08T12:00:00Z"), now)
	if err != nil || early == nil || !early.Occurrence.EndsAt.Equal(instant(t, "2026-03-09T06:00:00Z")) {
		t.Errorf("前一次里开始的：得到 %+v, %v", early, err)
	}
	late, err := Covering([]*database.MaintenanceWindow{w}, Target{}, instant(t, "2026-03-09T05:10:00Z"), now)
	if err != nil || late == nil || !late.Occurrence.EndsAt.Equal(instant(t, "2026-03-10T05:00:00Z")) {
		t.Errorf("两次都在里面的：取结束晚的，得到 %+v, %v", late, err)
	}
}
