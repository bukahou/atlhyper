package model

import "errors"

// ErrInvalidMaintenanceWindow 维护时段的输入不合规；接口据此返回 400，文案原样返回给填的人
var ErrInvalidMaintenanceWindow = errors.New("维护时段不合规")

// MaintenanceWindow 一条维护时段。两种各用各的字段，用不上的为 null（weekdays 为空数组）
type MaintenanceWindow struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	ClusterID string `json:"clusterId"` // 空 = 全部集群
	Namespace string `json:"namespace"` // 空 = 全部命名空间
	Subject   string `json:"subject"`   // 空 = 全部对象；主体键，与静默的 subject 同一种写法
	Kind      string `json:"kind"`      // once 一次性 / weekly 每周

	// 一次性的起止（RFC 3339，UTC）
	StartsAt *string `json:"startsAt"`
	EndsAt   *string `json:"endsAt"`
	// 每周的：星期几（0 = 周日 … 6 = 周六）、当地时刻 HH:MM、多少分钟、IANA 时区名
	Weekdays        []int   `json:"weekdays"`
	StartTime       *string `json:"startTime"`
	DurationMinutes *int    `json:"durationMinutes"`
	TimeZone        *string `json:"timeZone"`

	Enabled bool `json:"enabled"`
	// State 现在：active 在时段里 / upcoming 还没到（每周的等下一次）/ ended 一次性的已结束 / disabled 停用
	State string `json:"state"`
	// Occurrence 正在进行的那一次；没在进行的为下一次；已结束、停用的为 null
	Occurrence *MaintenanceOccurrence `json:"occurrence"`

	CreatedBy string `json:"createdBy"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// MaintenanceOccurrence 时段的一次（RFC 3339，UTC）；结束时刻本身已不在里面
type MaintenanceOccurrence struct {
	StartsAt string `json:"startsAt"`
	EndsAt   string `json:"endsAt"`
}

// MaintenanceWindowLimits 填表要用的上限，随列表一起给
type MaintenanceWindowLimits struct {
	MaxWindows         int `json:"maxWindows"`         // 一共最多几条
	MaxDurationMinutes int `json:"maxDurationMinutes"` // 一次最长多少分钟（两种都一样）
	MaxNameLength      int `json:"maxNameLength"`      // 名字最多几个字
}

// MaintenanceWindowRequest 新建 / 修改（整体替换）一条维护时段。
//
// 用指针分辨「没传」与「传了空」：范围三项、名字、种类、开关都必须给出，少传一项不当成「全部」或「停用」；
// 另一种才用的字段不给（或 null、空数组）
type MaintenanceWindowRequest struct {
	Name      *string `json:"name"`
	ClusterID *string `json:"clusterId"`
	Namespace *string `json:"namespace"`
	Subject   *string `json:"subject"`
	Kind      *string `json:"kind"`
	Enabled   *bool   `json:"enabled"`

	StartsAt *string `json:"startsAt,omitempty"`
	EndsAt   *string `json:"endsAt,omitempty"`

	Weekdays        []int   `json:"weekdays,omitempty"`
	StartTime       *string `json:"startTime,omitempty"`
	DurationMinutes *int    `json:"durationMinutes,omitempty"`
	TimeZone        *string `json:"timeZone,omitempty"`
}
