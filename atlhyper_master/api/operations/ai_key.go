package operations

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/investigate/llm"
	_ "AtlHyper/atlhyper_master/investigate/llm/vendors" // 登记各家模型厂商
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// CreateAIKey 新建一把模型密钥
func (s *AdminService) CreateAIKey(ctx context.Context, k *database.AIKey) error {
	if err := checkAddressFilled(k); err != nil {
		return err
	}
	if err := checkKeylessAddress(k); err != nil {
		return err
	}
	return s.aiKeyRepo.Create(ctx, k)
}

// checkAddressFilled 没有默认地址的厂商，接口地址必须填
func checkAddressFilled(k *database.AIKey) error {
	if !llm.AddressMissing(k.Provider, k.BaseURL) {
		return nil
	}
	return model.NewInputProblem(model.ErrInvalidAIKey, "baseUrl", model.ProblemAddressRequired, nil, "这个厂商没有默认的地址，接口地址要填")
}

// checkKeylessAddress 没有密钥的，地址只能是厂商的官方地址（自己部署的服务不限）
func checkKeylessAddress(k *database.AIKey) error {
	if k.APIKey != "" || llm.KeylessAddressAllowed(k.Provider, k.BaseURL) {
		return nil
	}
	return model.NewInputProblem(model.ErrInvalidAIKey, "apiKey", model.ProblemKeyForAddress, nil, "自己填接口地址时要填密钥；不填密钥只能用官方地址")
}

// UpdateAIKey 改一把模型密钥，用着它的模型跟着变。换了厂商，或接口地址的主机、端口、协议变了，要重新填密钥
func (s *AdminService) UpdateAIKey(ctx context.Context, id int64, change model.AIKeyChange) (*database.AIKey, error) {
	was, err := s.aiKeyRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if was == nil {
		return nil, model.ErrAIKeyNotFound
	}
	next := *was
	if change.Name != nil {
		next.Name = *change.Name
	}
	if change.Provider != nil {
		next.Provider = *change.Provider
	}
	if change.BaseURL != nil {
		next.BaseURL = *change.BaseURL
	}
	next.UpdatedAt = time.Now()
	if err := checkAddressFilled(&next); err != nil {
		return nil, err
	}
	if change.APIKey != "" {
		next.APIKey, next.Unreadable = change.APIKey, false
		return &next, s.aiKeyRepo.Replace(ctx, &next)
	}
	stored := was.APIKey != "" || was.Unreadable
	if stored && !model.APIDestination(was.Provider, was.BaseURL).SameAs(model.APIDestination(next.Provider, next.BaseURL)) {
		return nil, model.NewInputProblem(model.ErrInvalidAIKey, "apiKey", model.ProblemSecretAgain, nil, "换了厂商或接口地址，密钥要重新填")
	}
	if !stored {
		if err := checkKeylessAddress(&next); err != nil {
			return nil, err
		}
	}
	kept, err := s.aiKeyRepo.UpdateKeepingSecret(ctx, &next, was)
	if err != nil {
		return nil, err
	}
	if !kept {
		return nil, model.ErrAIKeyChanged
	}
	return &next, nil
}

// DeleteAIKey 删一把模型密钥；还有模型在用时不删，写明是哪几个
func (s *AdminService) DeleteAIKey(ctx context.Context, id int64) error {
	deleted, err := s.aiKeyRepo.DeleteUnused(ctx, id)
	if err != nil || deleted {
		return err
	}
	k, err := s.aiKeyRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if k == nil {
		return model.ErrAIKeyNotFound
	}
	providers, err := s.aiProviderRepo.List(ctx)
	if err != nil {
		return err
	}
	models := []string{}
	for _, p := range providers {
		if p.KeyID == id {
			models = append(models, p.Name)
		}
	}
	return model.NewInputProblem(model.ErrAIKeyInUse, "id", model.ProblemKeyInUse, map[string]any{"models": models}, "还在用它的模型：%v", models)
}
