// atlhyper_master_v2/notifier/template/alert_renderer.go
// 告警消息渲染：单条 / 分组 × Slack / 邮件
package template

import (
	"bytes"
	"embed"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"text/template"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/untrusted"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
	"AtlHyper/atlhyper_master_v2/notifier/channel"
	"AtlHyper/atlhyper_master_v2/wording"
)

//go:embed templates/alert_*.tmpl
var alertTemplateFS embed.FS

const (
	// slackBodyLimit Slack 一个文本块的长度上限是 3000 字符，留一点余量；超了整条消息会被拒收
	slackBodyLimit = 2900
	// groupItemLimit 一条分组消息里最多逐条列出多少条告警，其余只报数量
	groupItemLimit = 20
	// incidentDetailPath 事件详情页在前端的路径（后面接事件号，作为路径的一段转义）
	incidentDetailPath = "/incidents/"
)

// Item 一条通知里的一条告警，以及这次要告诉收件人的变化。
// Kind 与告警自身的 Kind 可以不同：重复提醒时告警的 Kind 仍是它最近一次的变化
type Item struct {
	Alert alert.Alert
	Kind  alert.Kind
	// Impacted 拓扑归并：归到这条告警（源头）下面的受影响主体；消息里写成「影响范围」
	Impacted []string
	// Affected 被这一起连带、自己没开事件的对象（实体键）；写在「影响范围」那一行里
	Affected []string
}

// AlertRenderer 告警消息渲染器
type AlertRenderer struct {
	publicURL string         // Master 的对外地址；空 = 消息里不带页面链接
	location  *time.Location // 消息里时间的显示时区
	language  LanguageSource
	templates map[string]*template.Template
}

// displayTimeLayout 消息里的时间格式：带时区缩写（如 JST / UTC），读的人不用猜是哪个时区
const displayTimeLayout = "2006-01-02 15:04:05 MST"

// LanguageSource 此刻用哪种语言写（后台写作语言的设置）；每渲染一条消息问一次
type LanguageSource func() wording.Language

// messageView 模板的输入：一条消息
type messageView struct {
	Title     string
	Items     []itemView
	Omitted   string // 分组过大时：另有几条没有逐条列出；空 = 都列出了
	LinkLabel string // 邮件里链接前面的名字
	LinkText  string // Slack 里链接的字
}

// itemView 模板的输入：消息里的一条告警
type itemView struct {
	Head   string      // 严重度 · 主体 · 摘要
	Fields []fieldView // 逐行展示的字段（单条消息用）
	Brief  string      // 压成一行的要点（分组消息用）
	Link   string      // 事件详情页；空 = 不带
}

type fieldView struct {
	Label string
	Value string
}

// NewAlertRenderer 创建告警消息渲染器。publicURL 为空时消息里不带页面链接；location 为 nil 时按 UTC 显示时间；
// language 为 nil 时一直用默认语言
func NewAlertRenderer(publicURL string, location *time.Location, language LanguageSource) (*AlertRenderer, error) {
	if location == nil {
		location = time.UTC
	}
	if language == nil {
		language = func() wording.Language { return wording.Default }
	}
	renderer := &AlertRenderer{
		publicURL: strings.TrimRight(strings.TrimSpace(publicURL), "/"),
		location:  location,
		language:  language,
		templates: make(map[string]*template.Template),
	}
	for _, layout := range []string{"single", "group"} {
		for _, receiverType := range []string{database.NotifyReceiverSlack, database.NotifyReceiverEmail} {
			name := fmt.Sprintf("alert_%s_%s", layout, receiverType)
			parsed, err := template.ParseFS(alertTemplateFS, "templates/"+name+".tmpl")
			if err != nil {
				return nil, fmt.Errorf("解析模板 %s 失败: %w", name, err)
			}
			renderer.templates[layout+"_"+receiverType] = parsed
		}
	}
	return renderer, nil
}

// Render 把一批告警渲染成发给某类接收人的一条消息。一条用单条模板，多条用分组模板
func (r *AlertRenderer) Render(receiverType string, items []Item, now time.Time) (*channel.Message, error) {
	if len(items) == 0 {
		return nil, fmt.Errorf("没有可渲染的通知")
	}
	layout := "single"
	if len(items) > 1 {
		layout = "group"
	}
	tmpl, ok := r.templates[layout+"_"+receiverType]
	if !ok {
		return nil, fmt.Errorf("没有适用于接收人类型 %q 的模板", receiverType)
	}

	// 告警内容来自集群，不可信：每一段动态文字都先处理
	escape, format := outgoingText(receiverType)

	c := wording.Of(r.language())
	view := messageView{Title: escape(messageTitle(c, items)), LinkLabel: c.Message.LinkLabel, LinkText: c.Message.LinkText}
	listed := items
	if len(listed) > groupItemLimit {
		view.Omitted = wording.Fill(c.Message.Omitted, "n", len(listed)-groupItemLimit)
		listed = listed[:groupItemLimit]
	}
	for _, item := range listed {
		view.Items = append(view.Items, r.itemView(c, item, now, escape))
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, view); err != nil {
		return nil, fmt.Errorf("渲染模板失败: %w", err)
	}
	body := strings.TrimSpace(buf.String())
	if receiverType == database.NotifyReceiverSlack {
		body = truncateRunes(body, slackBodyLimit)
	}
	// 标题也按接收人类型转义：Slack 把它当作消息的纯文本摘要，同样会解析控制序列
	return &channel.Message{Subject: view.Title, Body: body, Format: format, Language: string(c.Language)}, nil
}

// RenderTest 测试消息：只用来验证接收人配置能否送达，不对应任何告警
func (r *AlertRenderer) RenderTest(receiverName string, now time.Time) *channel.Message {
	c := wording.Of(r.language())
	return &channel.Message{
		Subject:  c.Message.TestSubject,
		Body:     wording.Fill(c.Message.TestBody, "receiver", escapeSlack(receiverName), "time", r.formatTime(now)),
		Format:   "text",
		Language: string(c.Language),
	}
}

// messageTitle 单条：[集群] 严重度 · 主体 · 一句话摘要；分组：[集群] N 条通知（最高严重度）
func messageTitle(c *wording.Copy, items []Item) string {
	first := items[0].Alert
	if len(items) == 1 {
		return fmt.Sprintf("[%s] %s", first.ClusterID, itemHead(c, &first))
	}
	highest := first.Severity
	for _, item := range items[1:] {
		highest = alert.MaxSeverity(highest, item.Alert.Severity)
	}
	return wording.Fill(c.Message.GroupTitle, "cluster", first.ClusterID, "n", len(items), "severity", severityText(c, highest))
}

// itemHead 严重度 · 主体 · 摘要。主体写成「类型 命名空间/名字」（aiops.DescribeEntityIn，与页面同一种说法；
// 不是实体键的如域名原样）；没有主体的告警（如心跳）用告警标题占位
func itemHead(c *wording.Copy, a *alert.Alert) string {
	subject := aiops.DescribeEntityIn(c, a.Label(alert.LabelSubject))
	if subject == "" {
		subject = a.TitleText(c)
	}
	parts := []string{severityText(c, a.Severity), subject}
	if summary := a.SummaryText(c); summary != "" {
		parts = append(parts, summary)
	}
	return strings.Join(parts, " · ")
}

func (r *AlertRenderer) itemView(c *wording.Copy, item Item, now time.Time, escape func(string) string) itemView {
	a, label := &item.Alert, &c.Message.Labels
	kind := fieldView{label.Kind, KindText(c, item.Kind)}
	fields := []fieldView{kind}
	brief := []fieldView{kind} // 分组消息里每条只占一行：变化、根因、峰值风险、持续时间；源头恢复时还有影响对象
	add := func(label, value string) {
		if value != "" {
			fields = append(fields, fieldView{label, escape(value)})
		}
	}
	addBrief := func(label, value string) {
		if value != "" {
			add(label, value)
			brief = append(brief, fields[len(fields)-1])
		}
	}
	// 主体、根因实体、影响范围与标题同一种说法（aiops.DescribeEntityIn；不是实体键的如域名原样）
	add(label.Subject, aiops.DescribeEntityIn(c, a.Label(alert.LabelSubject)))
	addBrief(label.RootCause, aiops.DescribeEntityIn(c, a.Detail(alert.DetailRootCause)))
	add(label.Members, a.Detail(alert.DetailMemberCount))
	addBrief(label.PeakRisk, a.Detail(alert.DetailPeakRisk))
	addBrief(label.Duration, formatDuration(c, alertDuration(a, now)))
	if recurrence := a.Detail(alert.DetailRecurrence); recurrence != "0" {
		add(label.Recurrence, recurrence)
	}
	if item.Kind == alert.KindFlapping {
		add(label.Occurrences24h, a.Detail(alert.DetailOccurrences24h))
	}
	if item.Kind == alert.KindReoccurring {
		add(label.Reoccurrences, a.Detail(alert.DetailReoccurrences))
	}
	add(label.LastHeartbeat, r.formatStamp(a.Detail(alert.DetailLastHeartbeat)))
	if gap := a.Detail(alert.DetailTelemetryGap); gap != "" && item.Kind != alert.KindResolved {
		add(label.TelemetryBlind, c.Message.TelemetryGap)
		add(label.TelemetryLook, telemetryFirstLook(c, gap))
	}
	add(label.EventReason, a.Detail(alert.DetailEventReason))
	add(label.EventCount, a.Detail(alert.DetailEventCount))
	add(label.ProbeFailures, a.Detail(alert.DetailProbeFailures))
	add(label.ProbeError, probeErrorText(c, a.Detail(alert.DetailProbeError)))
	add(label.CertDaysLeft, a.Detail(alert.DetailCertDaysLeft))
	add(label.CertNotAfter, r.formatStamp(a.Detail(alert.DetailCertNotAfter)))
	add(label.GroupTargets, groupTargetsText(c, a))
	add(label.StartedAt, r.formatTime(a.StartsAt))
	add(label.Impact, impactedText(c, item.Impacted, item.Affected))
	if item.Kind == alert.KindResolved {
		addBrief(label.ImpactOutcome, impactOutcomeText(c, a))
	}

	briefTexts := make([]string, len(brief))
	for i, field := range brief {
		briefTexts[i] = field.Label + ": " + field.Value
	}
	return itemView{
		Head:   escape(itemHead(c, a)),
		Fields: fields,
		Brief:  strings.Join(briefTexts, " · "),
		Link:   r.incidentLink(a),
	}
}

// incidentLink 事件详情页的链接；没配对外地址、或告警不对应事件时为空
func (r *AlertRenderer) incidentLink(a *alert.Alert) string {
	return r.incidentLinkByID(a.Detail(alert.DetailIncidentID))
}

// incidentLinkByID 事件详情页的链接；没配对外地址或没有事件号时为空
func (r *AlertRenderer) incidentLinkByID(incidentID string) string {
	if r.publicURL == "" || incidentID == "" {
		return ""
	}
	return r.publicURL + incidentDetailPath + url.PathEscape(incidentID)
}

// alertDuration 已结束的告警算到结束时刻，持续中的算到现在
func alertDuration(a *alert.Alert, now time.Time) time.Duration {
	if a.EndsAt != nil {
		return a.EndsAt.Sub(a.StartsAt)
	}
	return now.Sub(a.StartsAt)
}

// KindText 变化的说法；没登记的照原码
func KindText(c *wording.Copy, kind alert.Kind) string {
	if text, ok := c.Message.Kinds[string(kind)]; ok {
		return text
	}
	return string(kind)
}

// SeverityText 严重度的中文说法（给模型看的策略说明用）
func SeverityText(severity alert.Severity) string {
	return severityText(wording.Of(wording.Default), severity)
}

func severityText(c *wording.Copy, severity alert.Severity) string {
	if text, ok := c.Words.Severities[string(severity)]; ok {
		return text
	}
	return string(severity)
}

// formatDuration 把时长写成「2 天 1 小时」「1 小时 5 分钟」「5 分钟」；最多两段
func formatDuration(c *wording.Copy, d time.Duration) string {
	m := &c.Message
	if d < time.Minute {
		return m.UnderMinute
	}
	days, hours, minutes := int(d/(24*time.Hour)), int(d/time.Hour)%24, int(d/time.Minute)%60
	type part struct {
		n           int
		alone, then string // 只有这一段时、还有别的段时的写法
	}
	var parts []part
	if days > 0 {
		parts = append(parts, part{days, m.Day, m.DayThen})
	}
	if hours > 0 {
		parts = append(parts, part{hours, m.Hour, m.HourThen})
	}
	if minutes > 0 && days == 0 {
		parts = append(parts, part{minutes, m.Minute, m.MinuteThen})
	}
	texts := make([]string, len(parts))
	for i, p := range parts {
		if texts[i] = wording.Fill(p.then, "n", p.n); len(parts) == 1 {
			texts[i] = wording.Fill(p.alone, "n", p.n)
		}
	}
	return strings.Join(texts, " ")
}

// outgoingText 消息里的每一段动态文字怎么处理（主体、摘要、方案标题等来自集群、用户输入与模型），与消息的格式：
// 并成一行、看不见的字符换成占位、太长的截断，免得一段文字看起来像多出来的几行，或把后面的字段与链接挤出消息；发往 Slack 的再转义
func outgoingText(receiverType string) (escape func(string) string, format string) {
	oneLine := func(text string) string { return truncateRunes(untrusted.Line(text), fieldLimit) }
	if receiverType == database.NotifyReceiverSlack {
		return func(text string) string { return escapeSlack(oneLine(text)) }, "markdown"
	}
	return oneLine, "text"
}

// fieldLimit 标题与每个字段最多留多少个字符（模型写的方案标题上限 300）
const fieldLimit = 800

// escapeSlack Slack 文本里 & < > 是控制字符（<!channel>、<链接|文字>），按官方约定转义
func escapeSlack(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text)
}

// truncateRunes 按字符数截断，被截断时以省略号结尾
func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit-1]) + "…"
}

// formatTime 按显示时区格式化时间
func (r *AlertRenderer) formatTime(at time.Time) string {
	return at.In(r.location).Format(displayTimeLayout)
}

// formatStamp 把 RFC 3339 时间串换成显示时区；解析不了（或为空）时原样返回
func (r *AlertRenderer) formatStamp(stamp string) string {
	at, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return stamp
	}
	return r.formatTime(at)
}

// maxImpactedListed 影响范围里最多列几个对象，其余写「等」
const maxImpactedListed = 5

// impactedText 「N 个对象：a、b、c 等」，每个写成「类型 命名空间/名字」；有被连带、没开事件的对象时接着写
// 「另有 M 个对象被连带：…」（没有受影响的事件时写「M 个对象被连带：…」）；都没有时为空串（不显示这一行）
func impactedText(c *wording.Copy, subjects, affected []string) string {
	m := &c.Message
	var parts []string
	if len(subjects) > 0 {
		parts = append(parts, wording.Fill(m.Impacted, "n", len(subjects), "list", listedSubjects(c, subjects)))
	}
	if len(affected) > 0 {
		sentence := m.Affected
		if len(subjects) > 0 {
			sentence = m.AlsoAffected
		}
		parts = append(parts, wording.Fill(sentence, "n", len(affected), "list", listedSubjects(c, affected)))
	}
	return strings.Join(parts, c.Words.ClauseSeparator)
}

// impactOutcomeText 源头恢复时归到它下面过的受影响主体现在怎样：「已一并恢复 N 个：…；已回落，确认中 K 个：…；仍未恢复 M 个：…」；
// 读不到状态的单写一段；都没有时为空串（不显示这一行）
func impactOutcomeText(c *wording.Copy, a *alert.Alert) string {
	var parts []string
	for _, key := range []string{alert.DetailImpactRecovered, alert.DetailImpactClearing, alert.DetailImpactOngoing, alert.DetailImpactUnknown} {
		if value := a.Detail(key); value != "" {
			subjects := strings.Split(value, ",")
			parts = append(parts, wording.Fill(c.Message.Outcomes[key], "n", len(subjects), "list", listedSubjects(c, subjects)))
		}
	}
	return strings.Join(parts, c.Words.ClauseSeparator)
}

// groupTargetsText 一组里前几个对象；以前落库的没有实体键，照当时写好的原文
func groupTargetsText(c *wording.Copy, a *alert.Alert) string {
	keys := a.Detail(alert.DetailCoGroupTargetKeys)
	if keys == "" {
		return a.Detail(alert.DetailCoGroupTargets)
	}
	count, _ := strconv.Atoi(a.Detail(alert.DetailCoGroupSize)) // 读不出数时不写「…」
	return alert.GroupTargetsText(c, strings.Split(keys, ","), count)
}

// listedSubjects 「a、b、c 等」，每个写成「类型 命名空间/名字」，过多时只列前几个
func listedSubjects(c *wording.Copy, subjects []string) string {
	listed := subjects
	suffix := ""
	if len(listed) > maxImpactedListed {
		listed, suffix = listed[:maxImpactedListed], c.Message.ListMore
	}
	names := make([]string, len(listed))
	for i, subject := range listed {
		names[i] = aiops.DescribeEntityIn(c, subject)
	}
	return strings.Join(names, c.Words.ListSeparator) + suffix
}
