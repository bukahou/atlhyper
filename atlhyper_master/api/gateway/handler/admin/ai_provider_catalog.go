package admin

// 接入模型时厂商怎么选：哪几家、新建时能不能选、默认选哪家、要不要密钥、密钥怎么规整，都在各家登记的说明里（llm.Vendor）。

import (
	"cmp"
	"strings"

	"AtlHyper/atlhyper_master/investigate/llm"
	_ "AtlHyper/atlhyper_master/investigate/llm/vendors" // 登记各家模型厂商
)

// problemVendorNotCreatable 新建（或把已有的换成它）时选了不可新建的厂商：400 invalid_params，field 为 provider
const problemVendorNotCreatable = "not_creatable"

// vendorCreatable 新建（或把已有的换成它）时能不能选这家
func vendorCreatable(vendor string) bool {
	v, known := llm.VendorOf(vendor)
	return known && v.Creatable
}

// apiKeyRequired 新建时是否必须填密钥
func apiKeyRequired(vendor string) bool {
	v, known := llm.VendorOf(vendor)
	return !known || v.KeyRequirement == llm.KeyRequired
}

// normalizeAPIKey 清理粘贴带入的杂质：各家都去首尾空白 / 换行，其余照这家的说明（llm.Vendor.CleanKey）
func normalizeAPIKey(vendor, raw string) (string, error) {
	key := strings.TrimSpace(raw)
	if v, known := llm.VendorOf(vendor); known && v.CleanKey != nil {
		return v.CleanKey(key)
	}
	return key, nil
}

// preselectedVendor 新建时默认选中的那一家
func preselectedVendor() string {
	for _, v := range llm.Vendors() {
		if v.Preselected {
			return v.ID
		}
	}
	return ""
}

// defaultVendorAmong 新建时默认选中的厂商：默认那一家在清单里就选它，否则选清单里第一家新建时可选的
func defaultVendorAmong(listed []ProviderModelInfo) string {
	preselected, first := preselectedVendor(), ""
	for _, m := range listed {
		if !m.Creatable {
			continue
		}
		if m.Provider == preselected {
			return preselected
		}
		first = cmp.Or(first, m.Provider)
	}
	return cmp.Or(first, preselected)
}
