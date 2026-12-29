package localaccounts

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/bukahou/akasha/pkg/idp/localaccount"
	"github.com/bukahou/akasha/pkg/idp/localaccount/sqlstore"

	"AtlHyper/atlhyper_master_v2/auth/accountmail"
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
	var mail localaccount.MessageSender // ⛔ 没有时要是真的 nil：装着空指针的接口会被内核当成配了
	if cfg.Mail != nil {
		mail = cfg.Mail
	}
	a.kernel, err = localaccount.NewAccounts(localaccount.Config{
		Users: users, Identifiers: users, Creator: users, Eraser: users, Passwords: a.passwords,
		// 都放库里：设定码管一天，计数与流程重启之后也要在
		Flows: store, LoginCounters: store, Codes: store, Epochs: store,
		Revoker: kernelRevoker{cfg.Sessions}, SessionsCheckedPerRequest: true,
		Messages: mail, Admission: localaccount.AdmissionFunc(onlyFromRoster),
		Policy: policy(cfg.SourceKnown), Keys: keys, SourceKey: sourceFrom,
		Events: observe, Logger: log.Slog(), Clock: now,
	})
	if err != nil {
		return nil, fmt.Errorf("装配本地账号: %w", err)
	}
	return a, nil
}

// mailsPerSource 同一个来源一个小时最多让我们寄几封验证码：一个人用不完全站的（accountmail.HourlyLimit），
// 几十个人从同一个办公室第一次来也够用
const mailsPerSource = accountmail.HourlyLimit / 2

// codeResend 对人说寄过之后隔多久能再寄。从登录页要的码隔一会儿才开始寄（最长 accountmail.MaxDelay），先后两次隔的时间会短这么多，
// 所以内核那边的间隔要减去它：不然到了说好的时候再要，内核仍当成太勤、不声不响地不寄
const codeResend = time.Minute

// policy 登录名认账号名，也认能拿来登录的邮箱。没写的都用内核的默认：连错 10 次起锁、越错越久（最长 55 分钟，每 5 分钟减一次），同一来源合计 50 次，设定码管 24 小时，
// 太常见的口令与登录名一样的口令不收；验证码 6 位、管 10 分钟、试错 5 次作废，同一个邮箱 10 分钟 3 封、一天 10 封，隔多久能再寄见 codeResend。
//
// 「自助注册」开着，是名单上的人凭验证码设第一个口令用的；能不能用由名单定（onlyFromRoster），不是谁都能注册
func policy(sourceKnown bool) localaccount.Policy {
	p := localaccount.Policy{
		Identifiers:  []localaccount.IdentifierKind{localaccount.IdentifierUsername, localaccount.IdentifierEmail},
		Registration: localaccount.RegistrationOpen,
		Password:     localaccount.PasswordPolicy{MinLength: MinPasswordLength, HashConcurrency: hashConcurrency},
		Send: localaccount.SendPolicy{PerSource: localaccount.SendWindow{Limit: mailsPerSource, Window: time.Hour},
			PerAddress: localaccount.SendWindow{Limit: 3, Window: 10 * time.Minute, Cooldown: codeResend - accountmail.MaxDelay}},
		ReauthWindow: session.RecentWindow,
	}
	if !sourceKnown { // 看到的多半是入口代理的地址，所有人都一样
		p.Login.SourceDimension = localaccount.SourceDimensionOff
		p.Send.PerSource = localaccount.SendWindow{Limit: -1}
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

// mailTimeout 停机时在途的验证码最多等多久：没寄出去的，本人再要一次就好
const mailTimeout = 10 * time.Second

// Stop 等在途的验证码寄完，停掉后台清理、等它退出。要在停止接请求之后调
func (a *LocalAccounts) Stop() {
	ctx, cancel := context.WithTimeout(context.Background(), mailTimeout)
	defer cancel()
	if err := a.WaitMail(ctx); err != nil {
		log.Warn("停机时还有验证码没寄完", "err", err)
	}
	if a.stop == nil {
		return
	}
	a.stop()
	a.done.Wait()
}

// WaitMail 等请求之外的寄信都做完：先是我们自己放出去的那几件（查名单、发码），它们再引出内核的投递
func (a *LocalAccounts) WaitMail(ctx context.Context) error {
	if a.cfg.Mail == nil {
		return nil
	}
	if err := a.cfg.Mail.Wait(ctx); err != nil {
		return err
	}
	return a.kernel.WaitDeliveries(ctx)
}

// Rules 页面照着说的几个数，取自内核生效的策略
func (a *LocalAccounts) Rules() Rules {
	p, throttle := a.kernel.Policy(), a.kernel.ThrottleRules()
	return Rules{MinPasswordLength: p.Password.MinLength, MaxPasswordLength: p.Password.MaxLength, SetupCodeTTL: p.Codes.SetupTTL,
		LockThreshold: throttle.Threshold, MaxLockout: throttle.MaxLockout,
		CodeDigits: codeDigits, CodeTTL: p.Codes.TTL, CodeResend: codeResend}
}
