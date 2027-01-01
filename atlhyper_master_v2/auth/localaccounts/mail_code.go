package localaccounts

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/bukahou/akasha/pkg/idp/localaccount"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/accountmail"
	"AtlHyper/atlhyper_master_v2/auth/membership"
)

// 凭寄到邮箱的验证码设口令。第一次来与忘了是同一条路：现在没有口令的走内核的注册，有的走内核的找回；两步用同一个判断（whoMaySet）选。
//
// 是谁、能不能，只看成员名单，而且在交给内核之前就看好：⛔ 不能省掉、也不能挪到内核发码之后。不在名单里的、停用的、用外部账号登录的、
// 邮箱还没证明过是他的，内核一次都不调 —— 不寄信，也不占任何人寄信的名额。
//
// 对外看不出这个邮箱是哪一种：第一步当场回答，查名单与发码都在请求之外、隔一会儿才开始（紧接着发来的请求也量不出来）；第二步凡是不能设的，都与码不对同一个回答

// codeDigits 内核的验证码几位（它没有列出来，由测试核对）
const codeDigits = 6

// ErrBadAccountInput 要码、改名字、补邮箱时填的不合格（*model.InputProblem 的 Kind）
var ErrBadAccountInput = errors.New("填的内容不合格")

// byCode 正凭寄到邮箱的码设口令的是谁，由成员名单定；放在 ctx 里，内核按邮箱找人、建号时以它为准（见 users.go）
type byCode struct {
	userID int64 // 0 = 没有能这样设口令的人
	email  string
	first  bool // 现在没有口令：设第一个
}

type byCodeKey struct{}

func withByCode(ctx context.Context, who byCode) context.Context {
	return context.WithValue(ctx, byCodeKey{}, &who)
}

func byCodeOf(ctx context.Context) *byCode {
	who, _ := ctx.Value(byCodeKey{}).(*byCode)
	return who
}

// onlyFromRoster 内核的注册只给名单上查出来、还没有口令的人走
func onlyFromRoster(ctx context.Context, _ localaccount.AdmitRequest) error {
	if who := byCodeOf(ctx); who == nil || who.userID == 0 || !who.first {
		return localaccount.NewError(localaccount.CodeAdmissionDenied, "没有经过成员名单")
	}
	return nil
}

// whoMaySet 名单上这个邮箱的人，能不能凭寄过去的码设口令。能不能都查同样的几样
func (a *LocalAccounts) whoMaySet(ctx context.Context, email string) (byCode, error) {
	standing, err := a.cfg.Roster.Find(ctx, a.cfg.DB, email)
	if err != nil {
		return byCode{}, unavailable("查名单", err)
	}
	who := byCode{userID: standing.UserID, email: email}
	if standing.Disabled || standing.Unconfirmed || standing.Method == membership.External {
		who.userID = 0
	}
	rec, err := a.passwords.LoadPassword(ctx, kernelID(who.userID))
	if err != nil {
		return byCode{}, unavailable("读口令", err)
	}
	who.first = who.userID != 0 && rec.Hash == ""
	return who, nil
}

// MailPasswordCode 要一个设口令的码。只说与这个邮箱在不在名单里无关的几种不行：不像邮箱（*model.InputProblem）、
// 没配发信（model.ErrMailNotConfigured）、读不出发信设置；其余的都在请求之外做，寄没寄只记日志
func (a *LocalAccounts) MailPasswordCode(ctx context.Context, email string, language wording.Language, client Client) error {
	address, err := emailInput(email)
	if err != nil {
		return err
	}
	if err := a.mailReady(ctx); err != nil {
		return err
	}
	a.cfg.Mail.LaterUnhurried(withSource(ctx, client.Address), "寄设密码的验证码", func(ctx context.Context) error {
		who, err := a.whoMaySet(ctx, address)
		if err != nil || who.userID == 0 {
			return err
		}
		kind := accountmail.ForgotPassword
		if who.first {
			kind = accountmail.FirstPassword
		}
		if err := a.mailCode(ctx, who, kind, language, client); localaccount.CodeOf(err) != localaccount.CodeThrottled {
			return err
		}
		return nil // 太勤了：内核与寄信那边各自记过日志，信箱里上一封的码还能用
	})
	return nil
}

// emailInput 填的邮箱换成名单上的写法；不是邮箱 → *model.InputProblem
func emailInput(raw string) (string, error) {
	address, ok := membership.ParseEmail(raw)
	switch {
	case address == "":
		return "", model.NewInputProblem(ErrBadAccountInput, "email", "required", nil, "邮箱不能为空")
	case !ok:
		return "", model.NewInputProblem(ErrBadAccountInput, "email", "format", nil, "邮箱格式不对")
	}
	return address, nil
}

func (a *LocalAccounts) mailReady(ctx context.Context) error {
	configured, err := a.mailConfigured(ctx)
	switch {
	case err != nil:
		return unavailable("读发信设置", err)
	case !configured:
		return model.ErrMailNotConfigured
	}
	return nil
}

func (a *LocalAccounts) mailConfigured(ctx context.Context) (bool, error) {
	if a.cfg.Mail == nil {
		return false, nil
	}
	return a.cfg.Mail.Configured(ctx)
}

// mailCode 让内核发一个设口令的码。who 要是刚从名单上查出来的人
func (a *LocalAccounts) mailCode(ctx context.Context, who byCode, kind accountmail.Kind, language wording.Language, client Client) error {
	if err := a.mailRoom(ctx, kind); err != nil {
		return err
	}
	ctx = accountmail.WithLetter(withByCode(ctx, who), kind, language)
	if who.first {
		return sentTooOften(a.kernel.Registration.Start(ctx, localaccount.RegistrationStart{Email: who.email}))
	}
	return sentTooOften(a.kernel.Recovery.Start(ctx, localaccount.RecoveryStart{Address: who.email, Device: client.Device}))
}

// sentTooOften 寄得太勤，不分是这个邮箱、这个来源还是全站的：按来源的那一维，别处说的是「从这个地址来的失败太多」，这里不是
func sentTooOften(err error) error {
	var kernel *localaccount.Error
	if !errors.As(err, &kernel) || kernel.Code != localaccount.CodeThrottled {
		return err
	}
	return &localaccount.Error{Code: localaccount.CodeThrottled, Dimension: localaccount.DimensionAddress, RetryAfter: kernel.RetryAfter}
}

// roomAgainAfter 这种信这一个小时寄满了，说多久之后再来：最早寄的几封过了一个小时才空出来，说不准，给个大概
const roomAgainAfter = 10 * time.Minute

// mailRoom 这种信这一个小时寄得太多时是 throttled
func (a *LocalAccounts) mailRoom(ctx context.Context, kind accountmail.Kind) error {
	room, err := a.cfg.Mail.HasRoom(ctx, kind)
	switch {
	case err != nil:
		return unavailable("数寄了几封", err)
	case !room:
		return &localaccount.Error{Code: localaccount.CodeThrottled, Dimension: localaccount.DimensionAddress, RetryAfter: roomAgainAfter}
	}
	return nil
}

// SetPasswordByCode 凭寄到邮箱的码设口令，设好就登录进来；以前的登录全部退出，连着的外部程序断开。
// 口令不合要求（password_rejected）时码还在。码不对、过期、用过了，与这个邮箱现在不能这样设口令，都是 model.ErrMailCodeInvalid
func (a *LocalAccounts) SetPasswordByCode(ctx context.Context, email, code, password string, client Client) (*PasswordSet, error) {
	address, _ := membership.ParseEmail(email) // 不像邮箱的名单里不会有
	code = cleanCode(code)
	who, err := a.whoMaySet(ctx, address)
	if err != nil {
		return nil, err
	}
	ctx, first := watchRegistration(withByCode(ctx, who), who.email)
	ctx, checked := watchPassword(withSource(ctx, client.Address))
	ctx, old := watchSessions(ctx)
	var step *localaccount.Step
	if who.first {
		step, err = a.setFirst(ctx, who, code, password, client)
	} else {
		step, err = a.kernel.Recovery.Complete(ctx, localaccount.RecoveryCompletion{Address: address, Code: code, NewPassword: password, Device: client.Device})
	}
	if first.lost {
		return nil, model.ErrMailCodeInvalid
	}
	if err != nil {
		return nil, mailCodeProblem(err)
	}
	a.emailProven(ctx, who)
	return a.passwordSet(ctx, step, checked, old, client), nil
}

// setFirst 设第一个口令。名单上还没注册的人没有登录着的；口令被命令收回过的，那时也都退出了 —— 照样再退一次，不留例外
func (a *LocalAccounts) setFirst(ctx context.Context, who byCode, code, password string, client Client) (*localaccount.Step, error) {
	// 找回那一条多读一次账号；这里也读一次，两条路一样快
	if _, err := a.cfg.Users.GetByID(ctx, who.userID); err != nil {
		return nil, unavailable("读账号", err)
	}
	done, err := a.kernel.Registration.Complete(ctx, localaccount.Registration{Email: who.email, Code: code, Password: password, Device: client.Device})
	if err != nil {
		return nil, err
	}
	settled, cancel := settling(ctx)
	defer cancel()
	_, revokeErr := a.cfg.Sessions.RevokeUser(settled, who.userID, database.SessionRevokeCredentials)
	noteKept(ctx, revokeErr)
	return done.Step, nil
}

// emailProven 他收得到寄到这个邮箱的码：以后也能拿它登录
func (a *LocalAccounts) emailProven(ctx context.Context, who byCode) {
	ctx, cancel := settling(ctx)
	defer cancel()
	if _, err := a.cfg.Users.UseEmailToSignIn(ctx, who.userID, who.email); err != nil {
		log.ErrorContext(ctx, "口令设好了，没标上能拿邮箱登录", "user_id", who.userID, "err", err)
	}
}

// notThisCode 内核说的这几种，对外都是码不对：说出来就看得出名单上的情形
var notThisCode = []localaccount.Code{localaccount.CodeInvalidCode, localaccount.CodeInvalidEmail, localaccount.CodeAccountDisabled,
	localaccount.CodeEmailTaken, localaccount.CodeAdmissionDenied, localaccount.CodeUserNotFound}

func mailCodeProblem(err error) error {
	if slices.Contains(notThisCode, localaccount.CodeOf(err)) {
		return model.ErrMailCodeInvalid
	}
	return err
}

// cleanCode 码从信里复制时常带着空格；用中文、日文输入法打的是全角数字
func cleanCode(code string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return -1
		case '０' <= r && r <= '９':
			return '0' + (r - '０')
		}
		return r
	}, code)
}

// CanMailCode 现在能不能寄验证码
func (a *LocalAccounts) CanMailCode(ctx context.Context) (bool, error) {
	configured, err := a.mailConfigured(ctx)
	if err != nil {
		return false, unavailable("读发信设置", err)
	}
	return configured, nil
}

// FindListed 名单上这个邮箱是哪个本地账号，给审计写「谁」用；没有返回 (nil, nil)。有没有都查同样的两次
func (a *LocalAccounts) FindListed(ctx context.Context, email string) (*database.User, error) {
	address, _ := membership.ParseEmail(email)
	standing, err := a.cfg.Roster.Find(ctx, a.cfg.DB, address)
	if err != nil {
		return nil, err
	}
	return a.cfg.Users.GetByID(ctx, standing.UserID)
}
