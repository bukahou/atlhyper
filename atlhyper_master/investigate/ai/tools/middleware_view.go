package tools

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/middleware/middlewareusers"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/model_v3/middleware"
)

// 交给模型的上限：清单里的几套、一套里的几个；砍掉几个写在 more* 里
const (
	maxMiddlewareSystems   = 30
	maxMiddlewareInstances = 20
	maxMiddlewareUsers     = 20
	maxMiddlewareProblems  = 20
	maxMiddlewareNames     = 5 // 一个服务用到的库、写的地址
	briefMiddlewareUsers   = 3
	briefMiddlewareProblem = 3
	// middlewareCurveFresh 曲线最后一个点比这还早时不说「现在」：一分钟一格，数送到还要一两分钟
	middlewareCurveFresh = 5 * time.Minute
)

type middlewareListForModel struct {
	State           model.MiddlewareListState `json:"state"`
	Note            string                    `json:"note,omitempty"`
	CheckedAt       *string                   `json:"checkedAt"`
	Total           int                       `json:"total"`
	Troubled        int                       `json:"troubled"`
	AddressesHidden bool                      `json:"addressesHidden,omitempty"`
	Systems         []middlewareForModel      `json:"systems"`
	MoreSystems     int                       `json:"moreSystems,omitempty"`
}

type middlewareForModel struct {
	ID           string                        `json:"id"`
	Kind         string                        `json:"kind"`
	Namespace    string                        `json:"namespace,omitempty"`
	Name         string                        `json:"name,omitempty"`
	Version      string                        `json:"version,omitempty"`
	Health       model.Tone                    `json:"health"`
	Means        string                        `json:"means,omitempty"` // 没有数是怎么回事；有 problems 时不带
	Problems     []middlewareProblem           `json:"problems,omitempty"`
	MoreProblems int                           `json:"moreProblems,omitempty"`
	Roles        []model.MiddlewareRole        `json:"roles,omitempty"`
	UsedBy       []middlewareUserForModel      `json:"usedBy"` // 没有报这一项为 null
	MoreUsers    int                           `json:"moreUsers,omitempty"`
	OnlyInTraces *middlewareTracesOnlyForModel `json:"onlyInTraces,omitempty"`
}

type middlewareProblem struct {
	Health model.Tone `json:"health"`
	Text   string     `json:"text"`
}

type middlewareUserForModel struct {
	Namespace   string   `json:"namespace"`
	Name        string   `json:"name"`
	Environment string   `json:"environment,omitempty"`
	PerSecond   float64  `json:"perSecond"`
	ErrorPct    float64  `json:"errorPct"`
	P95Ms       float64  `json:"p95Ms"`
	Databases   []string `json:"databases,omitempty"`
	Addresses   []string `json:"addresses,omitempty"`
}

type middlewareTracesOnlyForModel struct {
	Why     string   `json:"why"`
	Address string   `json:"address,omitempty"`
	MaybeID []string `json:"maybeId,omitempty"` // 对上了不止一套时是哪几套
}

type middlewareDetailForModel struct {
	middlewareForModel
	AddressesHidden bool                               `json:"addressesHidden,omitempty"`
	LastSeenAt      *string                            `json:"lastSeenAt,omitempty"`
	Primaries       []string                           `json:"primaries,omitempty"`
	Storage         *model.MiddlewareStorage           `json:"storage,omitempty"`
	Instances       []middlewareInstanceForModel       `json:"instances,omitempty"`
	MoreInstances   int                                `json:"moreInstances,omitempty"`
	LastHour        map[string]middlewareCurveForModel `json:"lastHour,omitempty"` // 说的是整套的
	LastHourNote    string                             `json:"lastHourNote,omitempty"`
}

// middlewareInstanceForModel 没有的读数不带
type middlewareInstanceForModel struct {
	Pod         string                             `json:"pod"`
	Role        string                             `json:"role"`
	Health      model.Tone                         `json:"health"`
	Means       string                             `json:"means,omitempty"`
	LastSeenAt  *string                            `json:"lastSeenAt,omitempty"`
	StartedAt   *string                            `json:"startedAt,omitempty"`
	Memory      *model.MiddlewareUsage             `json:"memory,omitempty"`
	Connections *model.MiddlewareUsage             `json:"connections,omitempty"`
	Disk        *model.MiddlewareDisk              `json:"disk,omitempty"`
	Redis       *model.MiddlewareRedis             `json:"redis,omitempty"`
	Queries     *model.MiddlewareQueries           `json:"queries,omitempty"`
	Database    *model.MiddlewareDatabase          `json:"database,omitempty"`
	Replication *model.MiddlewareReplication       `json:"replication,omitempty"`
	LastHour    map[string]middlewareCurveForModel `json:"lastHour,omitempty"`
}

// middlewareCurveForModel 一条曲线压成几个数。命中率低才是有事，给最低的；其余给最高的
type middlewareCurveForModel struct {
	Now       *float64 `json:"now"` // 最近几分钟没有数为 null
	Highest   *float64 `json:"highest,omitempty"`
	HighestAt string   `json:"highestAt,omitempty"`
	Lowest    *float64 `json:"lowest,omitempty"`
	LowestAt  string   `json:"lowestAt,omitempty"`
}

var middlewareListNotes = map[model.MiddlewareListState]string{
	model.MiddlewareNotReported: "没有收到过这一项（Station 是旧的版本，或刚起来还没有看过一遍）：集群里有没有数据库、缓存不知道，⛔ 不要说没有",
	model.MiddlewareOff:         "自动采集关着：只认得出有哪几套，不连、不收，所以没有它们的数；⛔ 不等于坏了",
	model.MiddlewareNone:        "自动采集开着，集群里一个都没有认出来；认不出的种类不会列在这里",
}

// middlewareStateText 没有数、连不上这些状态的说法；其余的（内存快满、主从断了……）与通知同一份说法
var middlewareStateText = map[string]string{
	middleware.StateNoData:             "在跑，但最近几分钟没有收到它的数",
	middleware.StateUnreachable:        "连不上（也可能是网络策略不让 Station 连，应用照样在用）",
	middleware.StateNeedsPassword:      "连得上，但要密码，没有它自己的数",
	middleware.StateRefused:            "连得上，但它不给看（受保护模式、账号没有权限，或那个端口要 TLS）",
	middleware.StateAccountRejected:    "给了只读账号，它说用户名或密码不对，没有它自己的数",
	middleware.StateAccountInvalid:     "给的只读账号写得不全或不能用，没有它自己的数",
	middleware.StateNeedsRestart:       "只读账号放好了，Station 重启一次之后才有它自己的数",
	middleware.StateAccountPending:     "只读账号刚放好，登录得上，正等第一个数",
	middleware.StateNeedsAccount:       "要给一个只读账号才采得到，没有它自己的数",
	middleware.StateNotRunning:         "Pod 没有在跑",
	middleware.StateNoPort:             "容器没有声明端口，不知道往哪连",
	middleware.StateNotCollected:       "自动采集关着，没有它的数",
	middleware.StateUnknown:            "这一次没有查成，不知道怎样",
	model.MiddlewareStatusOnlyInTraces: "只从链路里看到有人在用，没有它自己的数",
}

var middlewareWhyText = map[string]string{
	middlewareusers.WhyOutside:       "应用写的地址在这个集群里找不到，多半在集群外面",
	middlewareusers.WhyNotRecognized: "应用写的地址在集群里，但后面跑的不是认得出的那几种",
	middlewareusers.WhyAmbiguous:     "应用写的地址对上了不止一套，说不准是哪一套（maybeId）",
	middlewareusers.WhyOwnMachine:    "应用连的是它自己那台机器上的（localhost 或套接字文件）",
	middlewareusers.WhyNoAddress:     "应用的链路里没有写连的是哪个地址",
}

// middlewareMeans 一种状态的说法；正常的、不认识的为空
func middlewareMeans(code string) string {
	if text, ok := middlewareStateText[code]; ok {
		return text
	}
	return wording.Of(wording.Chinese).Middleware.Problems[code]
}

// middlewareProblemOf 哪一样不对、是哪个实例、多少
func middlewareProblemOf(f *model.MiddlewareFinding) middlewareProblem {
	if text, ok := middlewareStateText[f.Code]; ok { // 没有在跑、连不上：没有数可说。通知里的「原来连得上」这里说不准
		return middlewareProblem{Health: f.Tone, Text: f.Pod + " " + text}
	}
	fact := aiops.MiddlewareTrouble{Findings: []aiops.MiddlewareFact{{Code: f.Code, Pod: f.Pod, Value: f.Value, Limit: f.Limit, Pct: f.Pct, Seconds: f.Seconds}}}
	return middlewareProblem{Health: f.Tone, Text: middlewareMeans(f.Code) + "：" + fact.NotesIn(wording.Of(wording.Chinese))[0]}
}

func middlewareListOf(list *model.MiddlewareList) middlewareListForModel {
	out := middlewareListForModel{State: list.State, Note: middlewareListNotes[list.State], CheckedAt: list.CheckedAt, Total: len(list.Systems), AddressesHidden: list.AddressHidden, Systems: []middlewareForModel{}}
	for i := range list.Systems { // 有事的几套照去掉名单之后剩下的数
		if tone := list.Systems[i].Status.Tone; tone == model.ToneWarn || tone == model.ToneCrit {
			out.Troubled++
		}
		if i < maxMiddlewareSystems {
			one := middlewareOf(&list.Systems[i], briefMiddlewareUsers, briefMiddlewareProblem)
			for j := range one.UsedBy {
				one.UsedBy[j].Databases, one.UsedBy[j].Addresses = nil, nil
			}
			out.Systems = append(out.Systems, one)
		}
	}
	out.MoreSystems = len(list.Systems) - len(out.Systems)
	return out
}

func middlewareOf(s *model.MiddlewareSystem, maxUsers, maxProblems int) middlewareForModel {
	out := middlewareForModel{ID: s.ID, Kind: s.Kind, Namespace: s.Namespace, Name: s.Name, Version: s.Version, Health: s.Status.Tone, Roles: s.Roles}
	for i := range s.Findings[:min(len(s.Findings), maxProblems)] {
		out.Problems = append(out.Problems, middlewareProblemOf(&s.Findings[i]))
	}
	if out.MoreProblems = len(s.Findings) - len(out.Problems); len(s.Findings) == 0 {
		out.Means = middlewareMeans(s.Status.Code)
	}
	if s.UsersKnown {
		out.UsedBy = []middlewareUserForModel{}
		for _, u := range s.Users[:min(len(s.Users), maxUsers)] {
			out.UsedBy = append(out.UsedBy, middlewareUserForModel{Namespace: u.Namespace, Name: u.Service, Environment: u.Environment, PerSecond: u.PerSecond, ErrorPct: u.ErrorPct, P95Ms: u.P95Ms,
				Databases: u.Databases[:min(len(u.Databases), maxMiddlewareNames)], Addresses: u.Addresses[:min(len(u.Addresses), maxMiddlewareNames)]})
		}
		out.MoreUsers = len(s.Users) - len(out.UsedBy)
	}
	if t := s.TracesOnly; t != nil {
		one := middlewareTracesOnlyForModel{Why: middlewareWhyText[t.Why], Address: t.Address}
		for _, c := range t.Candidates[:min(len(t.Candidates), maxMiddlewareNames)] {
			one.MaybeID = append(one.MaybeID, c.ID)
		}
		out.OnlyInTraces = &one
	}
	return out
}

func middlewareDetailOf(s *model.MiddlewareSystem, addressesHidden bool) *middlewareDetailForModel {
	out := &middlewareDetailForModel{middlewareForModel: middlewareOf(s, maxMiddlewareUsers, maxMiddlewareProblems), AddressesHidden: addressesHidden,
		LastSeenAt: s.LastSeenAt, Primaries: s.Primaries, Storage: s.Storage}
	for _, i := range s.Instances[:min(len(s.Instances), maxMiddlewareInstances)] {
		out.Instances = append(out.Instances, middlewareInstanceForModel{Pod: i.Pod, Role: i.Role, Health: i.Status.Tone, Means: middlewareMeans(i.Status.Code), LastSeenAt: i.LastSeenAt, StartedAt: i.StartedAt,
			Memory: i.Memory, Connections: i.Connections, Disk: i.Disk, Redis: i.Redis, Queries: i.Queries, Database: i.Database, Replication: i.Replication})
	}
	out.MoreInstances = len(s.Instances) - len(out.Instances)
	return out
}

// addCurve 一条曲线压成几个数，写到它说的那个实例上；说的是整套的写在整套上，没有列出来的实例不要
func (m *middlewareDetailForModel) addCurve(c *model.MiddlewareCurve, fresh time.Time) {
	if len(c.Points) == 0 {
		return
	}
	at := &m.LastHour
	if c.Pod != "" {
		i := slices.IndexFunc(m.Instances, func(i middlewareInstanceForModel) bool { return i.Pod == c.Pod && i.Role == c.Role })
		if i < 0 {
			return
		}
		at = &m.Instances[i].LastHour
	}
	if *at == nil {
		*at = map[string]middlewareCurveForModel{}
	}
	(*at)[c.Key] = middlewareCurveOf(c, fresh)
}

func middlewareCurveOf(c *model.MiddlewareCurve, fresh time.Time) (out middlewareCurveForModel) {
	byValue := func(a, b model.TimeSeriesPoint) int {
		switch {
		case a.Value < b.Value:
			return -1
		case a.Value > b.Value:
			return 1
		}
		return 0
	}
	if c.Key == middleware.CurveHitPct {
		p := slices.MinFunc(c.Points, byValue)
		out.Lowest, out.LowestAt = &p.Value, p.Timestamp
	} else {
		p := slices.MaxFunc(c.Points, byValue)
		out.Highest, out.HighestAt = &p.Value, p.Timestamp
	}
	last := c.Points[len(c.Points)-1]
	if at, err := time.Parse(time.RFC3339, last.Timestamp); err == nil && at.After(fresh) {
		out.Now = &last.Value
	}
	return out
}
