package database

import (
	"context"
	"database/sql"
	"time"
)

// AIKey 一家模型厂商的一把密钥，连同它发往的地址。下面可以有任意多个模型（AIProvider.KeyID），换一处全都用新的
type AIKey struct {
	ID       int64
	Name     string // 备注名，可空
	Provider string // 厂商：gemini / openai / anthropic / ollama / bedrock
	BaseURL  string // 自定义 API 地址；空 = 这家的默认地址
	APIKey   string // 没有密钥（集群身份、自己部署的服务）为空；存着但解不开时也为空，见 Unreadable
	// Unreadable 库里存着密钥，但现有的加密密钥解不开（读出来时才有意义）
	Unreadable bool

	CreatedAt time.Time
	CreatedBy int64
	UpdatedAt time.Time
	UpdatedBy int64
}

// AIKeyRepository 模型密钥（落库前加密、读出后解密）
type AIKeyRepository interface {
	Create(ctx context.Context, k *AIKey) error
	// Replace 连密钥一起换成 k 里的
	Replace(ctx context.Context, k *AIKey) error
	// UpdateKeepingSecret 只改名字、厂商、地址，存着的密钥不动。库里的厂商与地址已经不是 from 的（刚被别人改过）时不改，返回 false
	UpdateKeepingSecret(ctx context.Context, k, from *AIKey) (bool, error)
	// DeleteUnused 没有模型在用时删掉；有模型在用、或本来就没有时返回 false
	DeleteUnused(ctx context.Context, id int64) (bool, error)
	GetByID(ctx context.Context, id int64) (*AIKey, error) // 没有时为 nil
	List(ctx context.Context) ([]*AIKey, error)
}

// AIKeyDialect 模型密钥 SQL 方言；密钥列一律是密文
type AIKeyDialect interface {
	Insert(k *AIKey) (query string, args []any)
	Replace(k *AIKey) (query string, args []any)
	UpdateKeepingSecret(k, from *AIKey) (query string, args []any)
	DeleteUnused(id int64) (query string, args []any)
	SelectByID(id int64) (query string, args []any)
	SelectAll() (query string, args []any)
	// UpdateAPIKey 只改密文（换加密密钥后重新加密用），⛔ 不动其他字段与 updated_at
	UpdateAPIKey(id int64, sealedAPIKey string) (query string, args []any)
	ScanRow(rows *sql.Rows) (*AIKey, error)
}

// AddModelWithKey 新建一把密钥与用它的一个模型（首次启动的种子配置用）
func AddModelWithKey(ctx context.Context, db *DB, k *AIKey, p *AIProvider) error {
	if err := db.AIKey.Create(ctx, k); err != nil {
		return err
	}
	p.KeyID = k.ID
	return db.AIProvider.Create(ctx, p)
}
