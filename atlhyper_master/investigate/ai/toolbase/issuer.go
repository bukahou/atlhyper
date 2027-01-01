package toolbase

import (
	"strconv"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/model_v3/testtools"
)

// ViaConversation 经由页面上的一次对话
func ViaConversation(id int64) string { return "conv:" + strconv.FormatInt(id, 10) }

// ViaIncident 经由一起事件的分析或复盘
func ViaIncident(id string) string { return "incident:" + id }

// ViaToken 经由一枚服务账号的访问令牌（MCP）
func ViaToken(id int64) string { return "token:" + strconv.FormatInt(id, 10) }

// ViaOAuthClient 经由成员本人允许过的一个外部程序（MCP）；clientID 是它说明文件的网址
func ViaOAuthClient(clientID string) string { return "oauth:" + clientID }

// issuerOf 下发者说明（随指令给 Agent、存进指令历史），拼法只在这一处：
// <通道>:<经由>:<谁>，谁 = user:<id> / service_account:<id> / system。
// 例：chat:conv:42:user:7、analysis:incident:inc-1:system、mcp:token:3:service_account:9、mcp:oauth:https://client.example.com/oauth/app:user:7
func issuerOf(c Caller) string {
	who := "system"
	switch c.Actor.Kind {
	case ActorUser:
		who = "user:" + strconv.FormatInt(c.Actor.UserID, 10)
	case ActorServiceAccount:
		who = "service_account:" + strconv.FormatInt(c.Actor.UserID, 10)
	}
	return string(c.Channel) + ":" + c.Via + ":" + who
}

// invocationOf 这次调用替谁做（放进 ctx 交给经 Agent 的工具）；hidden 是测试工具名单，这个通道不藏时不带
func invocationOf(c Caller, p channelPolicy, hidden testtools.List) *toolkit.Invocation {
	userID := c.Actor.UserID
	if c.Actor.Kind == ActorSystem {
		userID = 0
	}
	inv := &toolkit.Invocation{UserID: userID, Issuer: issuerOf(c), HistorySource: p.historySource, Allow: c.Allow, Ceiling: p.ceiling, TimeZone: c.TimeZone, Run: c.Run}
	if !p.keepsTestTools {
		inv.Hidden = hidden
	}
	return inv
}
