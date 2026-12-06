package admin

// 可接入的模型厂商：清单、显示名、要不要密钥、新建时默认选哪家，只在这里定义。
// 列表接口把它们随模型目录下发，新建时的校验也读这里。

// keyRequirement 新建时对密钥的要求（随列表接口下发，前端据此校验与提示）
const (
	keyRequired        = "required"        // 必须填
	keyClusterIdentity = "clusterIdentity" // 可以不填：留空走 SDK 凭证链（集群里是 Workload Identity Federation 免密钥）
	keySelfHosted      = "selfHosted"      // 可以不填：自部署的服务不要密钥
)

type providerVendor struct {
	id             string
	name           string
	keyRequirement string
}

// providerVendors 支持的厂商，顺序即下拉里的顺序
var providerVendors = []providerVendor{
	{id: "gemini", name: "Google Gemini", keyRequirement: keyRequired},
	{id: "openai", name: "OpenAI", keyRequirement: keyRequired},
	{id: "anthropic", name: "Anthropic Claude", keyRequirement: keyClusterIdentity},
	{id: "ollama", name: "Ollama (本地部署)", keyRequirement: keySelfHosted},
	{id: "bedrock", name: "AWS Bedrock", keyRequirement: keyRequired},
}

// defaultProviderVendor 新建时默认选中的厂商
const defaultProviderVendor = "anthropic"

// supportedProviders 支持的厂商 ID（与规格里的枚举对齐，见 ai_contract_test）
var supportedProviders = func() []string {
	ids := make([]string, len(providerVendors))
	for i, v := range providerVendors {
		ids[i] = v.id
	}
	return ids
}()

func vendorOf(id string) (providerVendor, bool) {
	for _, v := range providerVendors {
		if v.id == id {
			return v, true
		}
	}
	return providerVendor{}, false
}

// apiKeyRequired 新建时是否必须填密钥
func apiKeyRequired(provider string) bool {
	v, ok := vendorOf(provider)
	return !ok || v.keyRequirement == keyRequired
}

// defaultVendorAmong 新建时默认选中的厂商：默认厂商在可选清单里就选它，否则选清单里的第一家
func defaultVendorAmong(listed []ProviderModelInfo) string {
	for _, m := range listed {
		if m.Provider == defaultProviderVendor {
			return defaultProviderVendor
		}
	}
	if len(listed) > 0 {
		return listed[0].Provider
	}
	return defaultProviderVendor
}
