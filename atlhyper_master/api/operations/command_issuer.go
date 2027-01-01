package operations

import (
	"fmt"

	"AtlHyper/atlhyper_master/shared/model"
)

// historySource 指令历史里记的来源：调用方另给了就用它（如 3 档自己执行的方案记 ai），否则同下发通道
func historySource(req *model.CreateCommandRequest) string {
	if req.HistorySource != "" {
		return req.HistorySource
	}
	return req.Source
}

// issuer 指令的下发者，随指令带给 Agent 写进执行记录、存进指令历史：调用方给的（AI 工具经底座给出，如 chat:conv:<对话>:user:<id>），
// 否则 "user:<id>" 或来源（ai / web）
func issuer(req *model.CreateCommandRequest) string {
	if req.Issuer != "" {
		return req.Issuer
	}
	if req.UserID > 0 {
		return fmt.Sprintf("user:%d", req.UserID)
	}
	return req.Source
}
