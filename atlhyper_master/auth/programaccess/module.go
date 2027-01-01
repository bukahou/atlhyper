package programaccess

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/bukahou/akasha/pkg/idp/account"
	"github.com/bukahou/akasha/pkg/idp/clientmeta"
	"github.com/bukahou/akasha/pkg/idp/localaccount"
	"github.com/bukahou/akasha/pkg/idp/mcpaccess"
	"github.com/bukahou/akasha/pkg/idp/resource"
	"github.com/bukahou/akasha/pkg/idp/store/sqlstore"

	"AtlHyper/atlhyper_master/auth/reconfirm"
	"AtlHyper/atlhyper_master/shared/clientip"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
)

var log = logger.Module("ProgramAccess")

const (
	// keyLabel 从根密钥派生时的用途标签，与本地账号那两把互不相关。⚠️ 改它等于换密钥
	keyLabel = "atlhyper/program-access"
	// serverName 发现文件里给人看的名字
	serverName = "AtlHyper"
	// unusedIssuer 没打开时内核也要一个签发方：什么端点都不挂，它不会出现在任何地方
	unusedIssuer = "https://not-enabled.invalid"
)

// scopes 唯一的一种权限（允许页另按成员的等级说清看得到什么）
var scopes = []resource.Scope{{Name: ScopeRead, Description: map[string]string{
	"zh-CN": "以你现在的等级查看，不能改任何东西", "ja": "あなたの現在のレベルで閲覧（変更はできません）", "en": "Read what your current level can see; nothing can be changed"}}}

// ProgramAccess 外部程序的连接（对外 Facade）
type ProgramAccess struct {
	cfg      Config
	endpoint string // 成员在程序里填的地址；没打开时为空
	kernel   *mcpaccess.MCPAccess
	records  *sqlstore.MCPRecords
	trusted  clientmeta.TrustedPrefixes

	stop context.CancelFunc
	done sync.WaitGroup
}

// NewProgramAccess 校验配置并装配；不访问网络、不读写库（表建没建好见 CheckSchema）
func NewProgramAccess(cfg Config) (*ProgramAccess, error) { return newProgramAccess(cfg, scopes) }

func newProgramAccess(cfg Config, offered []resource.Scope) (*ProgramAccess, error) {
	if cfg.Users == nil {
		return nil, errors.New("外部程序的连接缺少账号的仓库")
	}
	if cfg.Waiting == nil {
		return nil, errors.New("外部程序的连接缺少连接请求的仓库")
	}
	secret, err := localaccount.DeriveKey([]byte(cfg.RootKey), keyLabel)
	if err != nil {
		return nil, fmt.Errorf("从 MASTER_ENCRYPTION_KEY 派生密钥: %w", err)
	}
	records, err := sqlstore.NewMCPRecords(cfg.DB, sqlstore.SQLite)
	if err != nil {
		return nil, fmt.Errorf("装配外部程序连接的存储: %w", err)
	}
	a := &ProgramAccess{cfg: cfg, records: records}
	issuer := unusedIssuer
	if cfg.Enabled {
		issuer = strings.TrimSuffix(cfg.PublicURL, "/")
		a.endpoint = issuer + EndpointPath
		if a.trusted, err = clientmeta.ParseTrustedPrefixes(trustedPrograms(cfg.TrustedPrograms)); err != nil {
			return nil, fmt.Errorf("MASTER_MCP_TRUSTED_PROGRAMS: %w", err)
		}
	}
	names := make([]string, 0, len(offered))
	for _, s := range offered {
		names = append(names, s.Name)
	}
	a.kernel, err = mcpaccess.NewMCPAccess(mcpaccess.Config{
		Issuer: issuer, Mount: IssuerPath,
		Server:          mcpaccess.Server{URL: issuer + EndpointPath, Name: serverName, Scopes: offered, InitialScopes: names},
		Secret:          string(secret),
		TrustedPrograms: a.trusted,
		Accounts:        usableMembers{users: cfg.Users, reconfirm: cfg.Reconfirm},
		Records:         boundedRecords{records, cfg.Waiting},
		RequestPage:     func(handle string) string { return pageAddress(RequestParam, handle) },
		RequestFailed:   requestFailed,
		SourceKey:       func(ctx context.Context) string { return clientip.Source(sourceFrom(ctx)) }, DocumentTransport: cfg.Transport,
		Events: noteProgram, Logger: log.Slog(),
	})
	if err != nil {
		return nil, fmt.Errorf("装配外部程序的连接: %w", err)
	}
	return a, nil
}

// trustedPrograms 默认的加上配置里的；同一个写了两遍不算错
func trustedPrograms(more []string) []string {
	all := []string{DefaultTrustedPrograms}
	for _, prefix := range more {
		if !slices.Contains(all, prefix) {
			all = append(all, prefix)
		}
	}
	return all
}

func pageAddress(param, value string) string {
	return PagePath + "?" + url.Values{param: {value}}.Encode()
}

// requestFailed 程序发来的请求不能接着走、也不能送回给它（它的回调地址还不可信）：到允许页上说明
func requestFailed(w http.ResponseWriter, r *http.Request, f *mcpaccess.RequestFailure) {
	http.Redirect(w, r, pageAddress(FailedParam, f.Reason), http.StatusSeeOther)
}

// Enabled 打开了没有
func (a *ProgramAccess) Enabled() bool { return a.cfg.Enabled }

// Endpoint 成员在程序里填的地址；没打开时为空
func (a *ProgramAccess) Endpoint() string { return a.endpoint }

// TrustedPrograms 信任哪些程序（启动日志用）
func (a *ProgramAccess) TrustedPrograms() []string { return a.trusted.Strings() }

// Register 挂上授权、令牌、撤销三个端点与两份发现文件。它们不靠 Cookie 认人，⛔ 不要放在挡跨站请求的中间件里面
func (a *ProgramAccess) Register(mux *http.ServeMux) {
	if !a.cfg.Enabled {
		return
	}
	kernel := http.NewServeMux()
	a.kernel.Register(kernel)
	mux.Handle("/", kernel)
	mux.Handle(AuthorizePath, boundAuthorize(askEveryTime(kernel)))
}

// CheckSchema 核对库里记着的身份内核的表结构版本够不够；不够就不该启动，否则要到有程序来连接时才报错
func (a *ProgramAccess) CheckSchema(ctx context.Context) error {
	if err := sqlstore.CheckSchema(ctx, a.cfg.DB, sqlstore.SQLite, sqlstore.ComponentMCPAccess); err != nil {
		return fmt.Errorf("外部程序的连接的表结构版本不够: %w", err)
	}
	return nil
}

// Start 后台定时清掉过期的记录
func (a *ProgramAccess) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	a.stop = cancel
	a.done.Go(func() { a.kernel.Run(ctx) })
}

// Stop 停掉后台清理，等它退出
func (a *ProgramAccess) Stop() {
	if a.stop == nil {
		return
	}
	a.stop()
	a.done.Wait()
}

// usableMembers 内核每次连接、续期、核对令牌都来问：这个成员现在能不能用
type usableMembers struct {
	users     Users
	reconfirm *reconfirm.Schedule
}

func (m usableMembers) AccountUsable(ctx context.Context, id account.UserID) (bool, error) {
	user, err := m.users.GetByID(ctx, accountID(id))
	if err != nil {
		return false, fmt.Errorf("读账号: %w", err)
	}
	if !usable(user) {
		return false, nil
	}
	if !isCall(ctx) && m.reconfirmDue(user) {
		log.InfoContext(ctx, "他要用外部账号重新登录一次，之后外部程序才能续期、才能连接", "user_id", user.ID, "provider", user.Upstream)
		return false, nil
	}
	return true, nil
}

// usable 服务账号不是人，不能授权程序（它有自己的令牌）
func usable(user *database.User) bool {
	return user != nil && user.IsPerson() && user.Status == database.UserStatusActive
}

func kernelID(id int64) account.UserID { return account.UserID(strconv.FormatInt(id, 10)) }

// accountID 认不出的编号当没有这个人（0 不是任何人的编号）
func accountID(id account.UserID) int64 {
	n, err := strconv.ParseInt(string(id), 10, 64)
	if err != nil || strconv.FormatInt(n, 10) != string(id) {
		return 0
	}
	return n
}
