package admin

// 可接入的模型厂商：清单、显示名、要不要密钥、新建时能不能选、新建时默认选哪家，只在这里定义。
// 列表接口把它们随模型目录下发，新建与改厂商时的校验也读这里。

// keyRequirement 新建时对密钥的要求（随列表接口下发，前端据此校验与提示）
const (
	keyRequired        = "required"        // 必须填
	keyClusterIdentity = "clusterIdentity" // 可以不填：留空走 SDK 凭证链（集群里是 Workload Identity Federation 免密钥）
	keySelfHosted      = "selfHosted"      // 可以不填：自部署的服务不要密钥
)

// problemVendorNotCreatable 新建（或把已有的换成它）时选了不可新建的厂商：400 invalid_params，field 为 provider
const problemVendorNotCreatable = "not_creatable"

type providerVendor struct {
	id             string
	name           string
	keyRequirement string
	// creatable 新建时可选。不可选的厂商已接入的照常显示、能改（厂商不变）、能删，适配层照旧，只是不能再新建或换成它
	creatable bool
}

// providerVendors 支持的厂商，顺序即下拉里的顺序
var providerVendors = []providerVendor{
	{id: "gemini", name: "Google Gemini", keyRequirement: keyRequired},
	{id: "openai", name: "OpenAI", keyRequirement: keyRequired, creatable: true},
	{id: "anthropic", name: "Anthropic Claude", keyRequirement: keyClusterIdentity, creatable: true},
	{id: "ollama", name: "Ollama (本地部署)", keyRequirement: keySelfHosted, creatable: true},
	{id: "bedrock", name: "AWS Bedrock", keyRequirement: keyRequired},
}

// defaultProviderVendor 新建时默认选中的厂商（须是新建时可选的）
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

// vendorCreatable 新建（或把已有的换成它）时能不能选这家
func vendorCreatable(provider string) bool {
	v, ok := vendorOf(provider)
	return ok && v.creatable
}

// apiKeyRequired 新建时是否必须填密钥
func apiKeyRequired(provider string) bool {
	v, ok := vendorOf(provider)
	return !ok || v.keyRequirement == keyRequired
}

// defaultVendorAmong 新建时默认选中的厂商：默认厂商在清单里就选它，否则选清单里第一家新建时可选的
func defaultVendorAmong(listed []ProviderModelInfo) string {
	first := ""
	for _, m := range listed {
		if !m.Creatable {
			continue
		}
		if m.Provider == defaultProviderVendor {
			return defaultProviderVendor
		}
		if first == "" {
			first = m.Provider
		}
	}
	if first != "" {
		return first
	}
	return defaultProviderVendor
}
