package localaccounts

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/bukahou/akasha/pkg/idp/localaccount"
	"github.com/bukahou/akasha/pkg/idp/localaccount/sqlstore"

	"AtlHyper/atlhyper_master_v2/auth/session"
	"AtlHyper/common/logger"
)

var log = logger.Module("LocalAccounts")

// 从根密钥派生时的用途标签：各用途得到互不相关的密钥。⚠️ 改它等于换密钥
const (
	codeKeyLabel   = "atlhyper/setup-codes"
	deviceKeyLabel = "atlhyper/devices"
)

// LocalAccounts 本地账号（对外 Facade）
type LocalAccounts struct {
	cfg       Config
	kernel    *localaccount.Accounts
	passwords watchedPasswords
	codes     localaccount.CodeStore
	now       func() time.Time

	stop context.CancelFunc
	done sync.WaitGroup
}

// NewLocalAccounts 校验配置并装配；不读写库（表建没建好见 CheckSchema）
func NewLocalAccounts(cfg Config) (*LocalAccounts, error) {
	if cfg.Users == nil || cfg.Sessions == nil || cfg.Roster == nil {
		return nil, errors.New("本地账号缺少账号的仓库、会话或成员名单")
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	store, err := sqlstore.NewStore(cfg.DB, sqlstore.SQLite, sqlstore.WithClock(now))
	if err != nil {
		return nil, fmt.Errorf("装配本地账号的存储: %w", err)
	}
	keys, err := deriveKeys(cfg.RootKey, cfg.PreviousRootKeys)
	if err != nil {
		return nil, err
	}
	a := &LocalAccounts{cfg: cfg, passwords: watchedPasswords{store, cfg.Roster, cfg.DB}, codes: store, now: now}
	users := localUsers{cfg.Users}
	a.kernel, err = localaccount.NewAccounts(localaccount.Config{
		Users: users, Identifiers: users, Creator: users, Eraser: users, Passwords: a.passwords,
		// 都放库里：设定码管一天，计数与流程重启之后也要在
		Flows: store, LoginCounters: store, Codes: store, Epochs: store,
		Revoker: kernelRevoker{cfg.Sessions}, SessionsCheckedPerRequest: true,
		Policy: policy(cfg.SourceKnown), Keys: keys, SourceKey: sourceFrom,
		Events: observe, Logger: log.Slog(), Clock: now,
	})
	if err != nil {
		return nil, fmt.Errorf("装配本地账号: %w", err)
	}
	return a, nil
}

// policy 登录名认账号名，也认能拿来登录的邮箱。没写的都用内核的默认：连错 10 次起锁、越错越久（最长 55 分钟，每 5 分钟减一次），同一来源合计 50 次，设定码管 24 小时，
// 太常见的口令与登录名一样的口令不收
func policy(sourceKnown bool) localaccount.Policy {
	p := localaccount.Policy{
		Identifiers:      []localaccount.IdentifierKind{localaccount.IdentifierUsername, localaccount.IdentifierEmail},
		UsernameRequired: true,
		Registration:     localaccount.RegistrationAdminOnly,
		Password:         localaccount.PasswordPolicy{MinLength: MinPasswordLength, HashConcurrency: hashConcurrency},
		ReauthWindow:     session.RecentWindow,
	}
	if !sourceKnown {
		p.Login.SourceDimension = localaccount.SourceDimensionOff
	}
	return p
}

func deriveKeys(root string, previous []string) (localaccount.KeyRing, error) {
	derive := func(label string) (localaccount.KeySet, error) {
		current, err := localaccount.DeriveKey([]byte(root), label)
		if err != nil {
			return localaccount.KeySet{}, fmt.Errorf("从 MASTER_ENCRYPTION_KEY 派生密钥: %w", err)
		}
		set := localaccount.KeySet{Current: current}
		for _, p := range previous {
			if key, err := localaccount.DeriveKey([]byte(p), label); err == nil { // 太短的旧密钥本来就派生不出东西，没有凭它签过的
				set.Previous = append(set.Previous, key)
			}
		}
		return set, nil
	}
	codes, err := derive(codeKeyLabel)
	if err != nil {
		return localaccount.KeyRing{}, err
	}
	devices, err := derive(deviceKeyLabel)
	return localaccount.KeyRing{Codes: codes, Devices: devices}, err
}

// CheckSchema 核对库里记着的身份内核的表结构版本够不够（升了内核而没加迁移就不够）；不够就不该启动，否则要到有人登录时才报错
func (a *LocalAccounts) CheckSchema(ctx context.Context) error {
	if err := sqlstore.CheckSchema(ctx, a.cfg.DB, sqlstore.SQLite); err != nil {
		return fmt.Errorf("本地账号的表结构版本不够: %w", err)
	}
	return nil
}

// Start 后台定时清掉过期的计数、码与流程
func (a *LocalAccounts) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	a.stop = cancel
	a.done.Go(func() { _ = a.kernel.RunMaintenance(ctx) }) // 只在 ctx 取消时返回，总是 nil
}

// Stop 停掉后台清理，等它退出
func (a *LocalAccounts) Stop() {
	if a.stop == nil {
		return
	}
	a.stop()
	a.done.Wait()
}

// Rules 页面照着说的几个数，取自内核生效的策略
func (a *LocalAccounts) Rules() Rules {
	p, throttle := a.kernel.Policy(), a.kernel.ThrottleRules()
	return Rules{MinPasswordLength: p.Password.MinLength, MaxPasswordLength: p.Password.MaxLength, SetupCodeTTL: p.Codes.SetupTTL,
		LockThreshold: throttle.Threshold, MaxLockout: throttle.MaxLockout}
}
