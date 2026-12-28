// atlhyper_master_v2/service/operations/user.go
// OpsUser 实现 — 用户写入
//
// admin 下用户接口（user*.go）的写入都经这里，Gateway 不直接访问数据库。
// 密码哈希与权限校验仍在 handler，此处只做数据存取。
package operations

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_master_v2/database"
)

// SessionRevoker 作废一个用户的全部网页登录（auth/session.Manager 满足）
type SessionRevoker interface {
	RevokeUser(ctx context.Context, userID int64, reason string) (int64, error)
}

// UserService 用户写入操作
type UserService struct {
	userRepo   database.UserRepository
	socialRepo database.SocialAccountRepository
	sessions   SessionRevoker
}

// NewUserService 创建 UserService
func NewUserService(userRepo database.UserRepository, socialRepo database.SocialAccountRepository, sessions SessionRevoker) *UserService {
	return &UserService{userRepo: userRepo, socialRepo: socialRepo, sessions: sessions}
}

func (s *UserService) CreateUser(ctx context.Context, user *database.User) error {
	return s.userRepo.Create(ctx, user)
}

// UpdateUser 改账号；停用时（Status != 1）同时作废这个用户的全部网页登录，重新启用也不复活
func (s *UserService) UpdateUser(ctx context.Context, user *database.User) error {
	if err := s.userRepo.Update(ctx, user); err != nil {
		return err
	}
	if user.Status == 1 {
		return nil
	}
	if _, err := s.sessions.RevokeUser(ctx, user.ID, database.SessionRevokeUserDisabled); err != nil {
		return fmt.Errorf("停用后作废登录: %w", err)
	}
	return nil
}

// DeleteUser 删除用户，连同它的外部身份与全部登录；同一个外部身份之后再登录是一个新的 0 级账号
func (s *UserService) DeleteUser(ctx context.Context, id int64) error {
	return s.userRepo.Delete(ctx, id)
}

// CreateFederatedUser 同一事务内建用户与外部身份行
// 身份已存在 → database.ErrIdentityExists；用户名被占 → database.ErrUsernameTaken
func (s *UserService) CreateFederatedUser(ctx context.Context, user *database.User, issuer, subject string) error {
	social := &database.SocialUser{Username: user.Username, Status: user.Status, SocialProfile: database.SocialProfile{DisplayName: user.DisplayName, Email: user.Email}}
	if err := s.socialRepo.CreateWithIdentity(ctx, social, &database.SocialIdentity{Issuer: issuer, Subject: subject, Email: user.Email}); err != nil {
		return err
	}
	user.ID, user.Kind = social.ID, database.UserKindSocial
	return nil
}

func (s *UserService) UpdateUserLastLogin(ctx context.Context, id int64, ip string) error {
	return s.userRepo.UpdateLastLogin(ctx, id, ip)
}
