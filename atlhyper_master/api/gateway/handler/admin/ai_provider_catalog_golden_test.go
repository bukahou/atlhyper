package admin

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/shared/goldenfile"
)

var updateVendorCatalog = flag.Bool("update-vendor-catalog", false, "按现在的代码重写 testdata/vendor_catalog.golden")

// 刚建好的库：可选的厂商与各家的型号（GET /api/v2/ai/providers 的原文），与每家新建、更换密钥时收什么、拒绝什么，都与录下来的一样
func TestListProviders_CatalogSameAsRecorded(t *testing.T) {
	m := newAIModels(t)
	var out strings.Builder
	listed := m.call(http.MethodGet, "/api/v2/ai/providers", "")
	fmt.Fprintf(&out, "=== GET /api/v2/ai/providers → %d ===\n%s\n", listed.Code, indented(t, listed.Body.Bytes()))
	for _, vendor := range []string{"gemini", "openai", "anthropic", "ollama", "bedrock", "openai-compatible", "nobody", ""} {
		for _, rest := range []string{``, `,"baseUrl":"https://llm.example.com"`, `,"baseUrl":"https://api.anthropic.com/"`,
			`,"apiKey":" placeholder\n"`, `,"apiKey":"Bearer place holder","baseUrl":"https://llm.example.com"`, `,"apiKey":"\"placeholder\""`} {
			body := `{"provider":"` + vendor + `"` + rest + `}`
			rec := m.call(http.MethodPost, "/api/v2/ai/keys", body)
			fmt.Fprintf(&out, "=== POST /api/v2/ai/keys %s → %d ===\n", body, rec.Code)
			if rec.Code != http.StatusCreated {
				fmt.Fprintf(&out, "%s\n", indented(t, rec.Body.Bytes()))
				continue
			}
			var created AIKeyResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&out, "state=%s masked=%s\n", created.State, created.Masked)
		}
	}
	// 已经接入的那几家照常能换密钥：填进来的怎么清理，从掩码看得出来
	for _, vendor := range []string{"gemini", "openai", "anthropic", "ollama", "bedrock", "openai-compatible"} {
		path := "/api/v2/ai/keys/" + itoa(m.storedKey(vendor, "sk-placeholder-0000", addressOf(vendor)))
		for _, key := range []string{` placeholder-key-1\n`, `Bearer place holder\n-key-2`, `\"placeholder-key-3\"`, `placeholder…key-4`} {
			rec := m.call(http.MethodPut, path, `{"apiKey":"`+key+`"}`)
			var saved AIKeyResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&out, "=== %s 换密钥 %s → %d ===\n", vendor, key, rec.Code)
			if rec.Code != http.StatusOK {
				fmt.Fprintf(&out, "%s\n", indented(t, rec.Body.Bytes()))
				continue
			}
			fmt.Fprintf(&out, "state=%s masked=%s\n", saved.State, saved.Masked)
		}
	}
	goldenfile.Check(t, "testdata/vendor_catalog.golden", out.String(), *updateVendorCatalog, "go test . -run TestListProviders_CatalogSameAsRecorded -update-vendor-catalog")
}

// addressOf 接口地址必填的厂商给一个，别家用默认的
func addressOf(vendor string) string {
	if llm.AddressMissing(vendor, "") {
		return "https://llm.example.com"
	}
	return ""
}

// indented 换行排好的 JSON，字段的先后不变
func indented(t *testing.T, raw []byte) string {
	t.Helper()
	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		t.Fatalf("%v：%s", err, raw)
	}
	return strings.TrimSpace(out.String())
}
