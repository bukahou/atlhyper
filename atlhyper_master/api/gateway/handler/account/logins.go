package account

import (
	"context"
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/model"
)

// OwnLogins 本人的网页登录（service/operations.UserService 满足）
type OwnLogins interface {
	EndOtherLogins(ctx context.Context, userID int64, keepSessionID string) (*model.EndedLogins, error)
}

// LoginsHandler 本人在几处登录着。两种账号都有
type LoginsHandler struct {
	logins   OwnLogins
	sessions middleware.AccessVerifier
}

// NewLoginsHandler 创建 LoginsHandler
func NewLoginsHandler(logins OwnLogins, sessions middleware.AccessVerifier) *LoginsHandler {
	return &LoginsHandler{logins: logins, sessions: sessions}
}

// EndedLoginsView 退出了几条登录
type EndedLoginsView struct {
	EndedSessions int `json:"endedSessions"`
	// ProgramsKept 登录都退出了，连着的外部程序可能没断干净：再做一次
	ProgramsKept bool `json:"programsKept"`
}

// EndedLoginsResponse 退出登录的回答（成员管理那边也用）
type EndedLoginsResponse struct {
	Message string          `json:"message"`
	Data    EndedLoginsView `json:"data"`
}

// WriteEndedLogins 写出退出登录的结果
func WriteEndedLogins(w http.ResponseWriter, ended *model.EndedLogins) {
	handler.WriteJSON(w, http.StatusOK, EndedLoginsResponse{Message: "已退出", Data: EndedLoginsView{EndedSessions: ended.Sessions, ProgramsKept: ended.ProgramsKept}})
}

// EndOthers 退出别处的登录，这台留着；连着的外部程序一起断开。
// 与断开程序一样，先读完请求体再认一次人：正被退出的那条登录慢慢传完的请求不算数
// POST /api/v2/auth/account/end-other-logins
func (h *LoginsHandler) EndOthers(w http.ResponseWriter, r *http.Request) {
	p, ok := readThenIdentify(w, r, h.sessions, &struct{}{})
	if !ok {
		return
	}
	middleware.RecordAuditTarget(r.Context(), "", p.Name)
	ended, err := h.logins.EndOtherLogins(r.Context(), p.UserID, p.SessionID)
	if err != nil {
		WriteFailure(r.Context(), w, err, SignedIn, Rules{})
		return
	}
	WriteEndedLogins(w, ended)
}
