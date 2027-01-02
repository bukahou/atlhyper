// vendor.go 各家模型厂商：每家在自己的包里交一份说明并登记，别处要按厂商分的事都从说明里读，⛔ 不认是哪一家。
package llm

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
)

// Vendor 一家模型厂商的说明
type Vendor struct {
	// ID 库里、接口里写的名字；规格的枚举里要有它
	ID string
	// Name 页面上的显示名，不分语言；自己部署的（KeySelfHosted）由页面按界面的语言在后面写明
	Name string
	// Order 下拉里的先后，小的在前
	Order int
	// GenAIName 链路里的名字：大模型约定的 gen_ai.provider.name。约定里没有这家的不写，照 ID
	GenAIName string
	// KeyRequirement 新建密钥时要不要填
	KeyRequirement KeyRequirement
	// OfficialURL 官方地址。用集群身份的（KeyClusterIdentity）要写：那张令牌只能发到这里
	OfficialURL string
	// AddressRequired 接口地址必须填：没有默认的去处（New 里同样要核对，库里可能存着没填的）
	AddressRequired bool
	// CleanKey 去掉首尾空白之后，这家的密钥还要怎么规整、什么样的不收；nil = 照原样。
	// 错误的文字会给填的人看，⛔ 不带密钥原文
	CleanKey func(key string) (string, error)
	// NeedsRegion 建客户端时要云区域（Config.Region）
	NeedsRegion bool
	// Creatable 新建时可选。不可选的厂商已接入的照常显示、能改（厂商不变）、能删，适配层照旧，只是不能再新建或换成它
	Creatable bool
	// Preselected 新建时默认选中它（须是新建时可选的）；只有一家
	Preselected bool
	// ModelsTyped 没有型号目录，型号由人填（各处部署的不一样）；上下文窗口按未知算
	ModelsTyped bool
	// DefaultModel 没写型号时用的；空 = 适配层不补。与库里的型号目录标成默认的那个相同
	DefaultModel string
	// New 建客户端
	New ProviderFactory
}

// ProviderFactory 创建 LLMClient 的工厂函数
type ProviderFactory func(cfg Config) (LLMClient, error)

// KeyRequirement 新建时对密钥的要求（随列表接口下发，前端据此校验与提示）
type KeyRequirement string

const (
	KeyRequired        KeyRequirement = "required"        // 必须填
	KeyClusterIdentity KeyRequirement = "clusterIdentity" // 可以不填：留空走 SDK 凭证链（集群里是 Workload Identity Federation 免密钥）
	KeySelfHosted      KeyRequirement = "selfHosted"      // 可以不填：自部署的服务不要密钥
)

// vendors 登记过的，键是 Vendor.ID
var vendors = map[string]Vendor{}

// Register 登记一家。由那一家自己的包在 init 里调（之后只读，所以不加锁）；
// 程序认得哪几家，看 investigate/llm/vendors 引用了谁
func Register(v Vendor) {
	if _, taken := vendors[v.ID]; taken || v.ID == "" || v.New == nil {
		panic(fmt.Sprintf("模型厂商 %q 没有名字、没写怎么建客户端，或登记了两次", v.ID))
	}
	vendors[v.ID] = v
}

// Vendors 登记过的各家，照下拉里的先后
func Vendors() []Vendor {
	return slices.SortedFunc(maps.Values(vendors), func(a, b Vendor) int {
		return cmp.Or(cmp.Compare(a.Order, b.Order), cmp.Compare(a.ID, b.ID))
	})
}

// VendorOf 按名字取一家的说明；没登记的返回 false
func VendorOf(id string) (Vendor, bool) {
	v, known := vendors[id]
	return v, known
}

// GenAIProviderName 一家在链路里的名字
func GenAIProviderName(id string) string { return cmp.Or(vendors[id].GenAIName, id) }

// AddressMissing 这家必须填接口地址，却没填
func AddressMissing(id, baseURL string) bool { return baseURL == "" && vendors[id].AddressRequired }

// KeylessAddressAllowed 没有密钥时能不能用这个地址：用集群身份的厂商只能是官方地址（不写地址就是它），那张令牌也是一把密钥；
// 别的厂商（自己部署的服务）没有密钥就什么都不带，地址随便填
func KeylessAddressAllowed(id, baseURL string) bool {
	v := vendors[id]
	if v.KeyRequirement != KeyClusterIdentity {
		return true
	}
	to := model.APIDestination(id, baseURL)
	return to.SameAs(model.APIDestination(id, "")) || to.SameAs(model.APIDestination(id, v.OfficialURL))
}

// NewLLMClient 根据配置创建 LLMClient（每次问模型都记一段链路，见 instrument.go）
// 上层调用此函数，无需直接依赖具体 provider 包
func NewLLMClient(cfg Config) (LLMClient, error) {
	c, err := newProviderClient(cfg)
	if err != nil {
		return nil, err
	}
	return instrument(c, cfg), nil
}

func newProviderClient(cfg Config) (LLMClient, error) {
	v, known := VendorOf(cfg.Provider)
	if !known {
		available := make([]string, 0, len(vendors))
		for _, v := range Vendors() {
			available = append(available, v.ID)
		}
		return nil, fmt.Errorf("unknown LLM provider: %q, available: %v", cfg.Provider, available)
	}
	return v.New(cfg)
}
