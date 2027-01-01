package programaccess

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"github.com/bukahou/akasha/pkg/idp/account"
	"github.com/bukahou/akasha/pkg/idp/audit"
	"github.com/bukahou/akasha/pkg/idp/mcpaccess"
)

// Program 一个外部程序
type Program struct {
	// ID 断开时交回来的编号：它说明文件的网址
	ID string
	// Host 那个网址的主机名：拿来告诉人「这是谁」的只有它
	Host string
	// ClaimedName 它自称的名字，没有人核实过；可空
	ClaimedName string
}

// Prompt 允许页要给人看的
type Prompt struct {
	// Ticket 点了之后原样交回来的凭证：只对这个人、这一次有效，5 分钟内点允许才算数。⛔ 不进日志与审计
	Ticket  string
	Program Program
	// ReturnsTo 允许之后把结果送去哪个网站（主机，可能带端口）
	ReturnsTo string
	// ReturnsToThisComputer 结果送去本机的一个程序：证明不了接收的就是它
	ReturnsToThisComputer bool
}

// Step 接着走的结果：RedirectURL 与 Prompt 恰好一个非空
type Step struct {
	// RedirectURL 把浏览器送去这里（程序的回调地址，带着授权码或没成的原因）。⛔ 不进日志与审计
	RedirectURL string
	Prompt      *Prompt
}

// Decision 点了允许或拒绝之后
type Decision struct {
	RedirectURL string // 同 Step.RedirectURL
	// ProgramID 是哪个程序；空 = 没有记下什么（请求在这期间已经不能用了）
	ProgramID string
}

// Continue 接着走一次连接，handle 是允许页地址里带来的。每次都问（ask_every_time.go）；请求已经走不下去的，给要跳去的地址，由程序说明。
// ⛔ userID 必须是现在登录着的那个人，由调用方认准
func (a *ProgramAccess) Continue(ctx context.Context, handle string, userID int64) (*Step, error) {
	if !a.cfg.Enabled {
		return nil, ErrNotEnabled
	}
	next, err := a.kernel.ContinueRequest(ctx, handle, kernelID(userID))
	if err != nil {
		return nil, problemOf(err)
	}
	if next.Prompt == nil {
		return &Step{RedirectURL: next.RedirectURL}, nil
	}
	p := next.Prompt
	back, err := url.Parse(p.RedirectURI)
	if err != nil || back.Host == "" {
		return nil, fmt.Errorf("%w: 回调地址认不出主机", ErrRequestInvalid)
	}
	return &Step{Prompt: &Prompt{Ticket: p.Ticket, Program: programOf(p.Program), ReturnsTo: back.Host, ReturnsToThisComputer: p.LocalRedirect}}, nil
}

// Allow 他点了允许；ticket 是 Continue 给的。调用方在这之后要再看一次登录还在不在：不在了就 Disconnect 刚允许的这个
func (a *ProgramAccess) Allow(ctx context.Context, ticket string, userID int64) (*Decision, error) {
	return a.decide(ctx, a.kernel.Allow, ticket, userID)
}

// Deny 他点了拒绝：没成的原因送回给程序
func (a *ProgramAccess) Deny(ctx context.Context, ticket string, userID int64) (*Decision, error) {
	return a.decide(ctx, a.kernel.Deny, ticket, userID)
}

type kernelDecision func(ctx context.Context, ticket string, userID account.UserID) (*mcpaccess.Decision, error)

func (a *ProgramAccess) decide(ctx context.Context, decide kernelDecision, ticket string, userID int64) (*Decision, error) {
	if !a.cfg.Enabled {
		return nil, ErrNotEnabled
	}
	ctx, noted := watchProgram(ctx)
	decision, err := decide(ctx, ticket, kernelID(userID))
	if err != nil {
		return nil, problemOf(err)
	}
	return &Decision{RedirectURL: decision.RedirectURL, ProgramID: noted.id}, nil
}

func programOf(p mcpaccess.Program) Program {
	return Program{ID: p.ID, Host: p.Name, ClaimedName: p.ClaimedName}
}

// problemOf 内核的错误换成本包的几个；别的（库出错）原样带着
func problemOf(err error) error {
	var failure *mcpaccess.RequestFailure
	switch {
	case errors.Is(err, mcpaccess.ErrInvalidHandle):
		return ErrRequestExpired
	case errors.Is(err, mcpaccess.ErrPromptChanged):
		return ErrPromptChanged
	case !errors.As(err, &failure):
		return fmt.Errorf("连接外部程序: %w", err)
	}
	switch failure.Reason {
	case mcpaccess.ReasonInvalidRequest:
		return fmt.Errorf("%w: %s", ErrRequestInvalid, failure.Detail)
	case mcpaccess.ReasonProgramUnavailable:
		return ErrProgramUnavailable
	}
	return fmt.Errorf("连接外部程序: %w", err)
}

// notedProgram 点的是哪个程序：内核只在事件里说，而审计要写它
type notedProgram struct{ id string }

type notedProgramKey struct{}

func watchProgram(ctx context.Context) (context.Context, *notedProgram) {
	noted := &notedProgram{}
	return context.WithValue(ctx, notedProgramKey{}, noted), noted
}

// noteProgram 内核在做完的那一刻、在这次请求的 ctx 里同步调它。这几件事内核自己都写了日志，这里不再写
func noteProgram(ctx context.Context, e audit.Event) {
	if noted, ok := ctx.Value(notedProgramKey{}).(*notedProgram); ok && (e.Kind == audit.ConsentGranted || e.Kind == audit.ConsentDenied) {
		noted.id = e.ClientID
	}
}
