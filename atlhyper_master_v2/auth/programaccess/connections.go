package programaccess

import (
	"context"
	"fmt"
	"net/url"
	"time"
)

// Connection 「已连接的程序」里的一项：他允许过、现在还管用的。不等于程序现在正连着
type Connection struct {
	Program     Program
	ConnectedAt time.Time
	// LastUsedAt 最近一次连接或续期，一直在用的大约每小时更新一次；零值 = 允许了，程序还没来取令牌
	LastUsedAt time.Time
}

// Connections 他已连接的程序，按连接的先后；没打开时一个都没有
func (a *ProgramAccess) Connections(ctx context.Context, userID int64) ([]Connection, error) {
	if !a.cfg.Enabled {
		return nil, nil
	}
	list, err := a.kernel.Connections(ctx, kernelID(userID))
	if err != nil {
		return nil, fmt.Errorf("列出已连接的程序: %w", err)
	}
	out := make([]Connection, 0, len(list))
	for _, c := range list {
		out = append(out, Connection{Program: programOf(c.Program), ConnectedAt: c.ConnectedAt, LastUsedAt: c.LastUsedAt})
	}
	return out, nil
}

// Disconnect 断开一个程序，下一次调用就被拒。返回错误 = 可能没断干净，要再调一次；这时它可能已经不在 Connections 里。
// 没有这个连接时也返回 nil。这个方法与下面两个都不随请求取消
func (a *ProgramAccess) Disconnect(ctx context.Context, userID int64, programID string) error {
	if err := a.kernel.Disconnect(ctx, kernelID(userID), programID); err != nil {
		return fmt.Errorf("断开外部程序: %w", err)
	}
	return nil
}

// DisconnectAll 断开他的全部程序：改了口令、口令被收回、停用之后都要调，⚠️ 在退出他的网页登录【之后】（反过来的话，拿着旧登录的人
// 可以在两步之间再点一次允许）。可以重复调；返回错误 = 可能没断干净，要再调。没打开 MCP 入口时也管用：以前开着时连上的，重新打开后还能用
func (a *ProgramAccess) DisconnectAll(ctx context.Context, userID int64) error {
	if err := a.kernel.DisconnectAll(ctx, kernelID(userID)); err != nil {
		return fmt.Errorf("断开他的全部外部程序: %w", err)
	}
	return nil
}

// EraseUser 删人时清掉他的连接与允许的记录；要先停用账号
func (a *ProgramAccess) EraseUser(ctx context.Context, userID int64) error {
	if err := a.kernel.EraseUser(ctx, kernelID(userID)); err != nil {
		return fmt.Errorf("清掉他的外部程序: %w", err)
	}
	return nil
}

// ProgramHost 编号 → 主机名（审计里写它）；认不出时原样
func ProgramHost(programID string) string {
	if u, err := url.Parse(programID); err == nil && u.Host != "" {
		return u.Host
	}
	return programID
}
