package vendors

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"

	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/store/database"
	_ "AtlHyper/atlhyper_master/store/database/engines" // 登记各种数据库
	"AtlHyper/atlhyper_master/store/database/repo"
)

// 每家的说明都写全了，名字不带哪一种语言的说明（页面按语言写）；照下拉里的先后排，默认选中的只有一家、而且新建时可选
func TestVendors_Described(t *testing.T) {
	preselected, places := []string{}, map[int]string{}
	for _, v := range llm.Vendors() {
		if v.Name == "" || v.Order == 0 || !slices.Contains([]llm.KeyRequirement{llm.KeyRequired, llm.KeyClusterIdentity, llm.KeySelfHosted}, v.KeyRequirement) {
			t.Errorf("%s 的说明没写全：%+v", v.ID, v)
		}
		if strings.ContainsFunc(v.Name, func(r rune) bool { return r > unicode.MaxASCII }) {
			t.Errorf("%s 的显示名 %q 带着某一种语言的字，别的语言的界面会照原样显示", v.ID, v.Name)
		}
		if other := places[v.Order]; other != "" {
			t.Errorf("%s 与 %s 都排第 %d", v.ID, other, v.Order)
		}
		places[v.Order] = v.ID
		if v.Preselected {
			preselected = append(preselected, v.ID)
			if !v.Creatable {
				t.Errorf("默认选中 %s，它却不能新建", v.ID)
			}
		}
	}
	if len(preselected) != 1 {
		t.Errorf("默认选中的应只有一家：%v", preselected)
	}
}

// 链路里的名字照大模型约定，约定里没有的照本项目的名字
func TestVendors_NamesInTraces(t *testing.T) {
	want := map[string]string{"anthropic": "anthropic", "openai": "openai", "gemini": "gcp.gemini", "bedrock": "aws.bedrock", "ollama": "ollama", "openai-compatible": "openai-compatible", "nobody": "nobody"}
	for id, name := range want {
		if got := llm.GenAIProviderName(id); got != name {
			t.Errorf("%s 在链路里叫 %q，应为 %q", id, got, name)
		}
	}
	for _, v := range llm.Vendors() {
		if want[v.ID] == "" {
			t.Errorf("%s 没有在这里写明链路里叫什么", v.ID)
		}
	}
}

// 没有密钥时：用集群身份的只能发到官方地址（所以说明里必须写），别家的地址随便填
func TestVendors_ClusterIdentityStaysOfficial(t *testing.T) {
	limited := 0
	for _, v := range llm.Vendors() {
		usesIdentity := v.KeyRequirement == llm.KeyClusterIdentity
		if !llm.KeylessAddressAllowed(v.ID, "") || llm.KeylessAddressAllowed(v.ID, "https://llm.example.com") == usesIdentity {
			t.Errorf("%s（%s）：没有密钥时能用的地址不对", v.ID, v.KeyRequirement)
		}
		if !usesIdentity {
			continue
		}
		limited++
		if v.OfficialURL == "" || !llm.KeylessAddressAllowed(v.ID, v.OfficialURL) {
			t.Errorf("%s 用集群身份，要写明官方地址，而且那里能用：%q", v.ID, v.OfficialURL)
		}
	}
	if limited == 0 {
		t.Error("没有一家用集群身份，这条什么都没核对")
	}
}

// 新库里的型号目录与登记的各家对得上：每家都有型号（写明由人填的一个都没有）、没有不认得的厂商，
// 每家标成默认的正好一个，与没写型号时适配层用的是同一个
func TestVendors_MatchSeededModels(t *testing.T) {
	db, err := database.NewDatabase(database.Config{Type: "sqlite", Path: filepath.Join(t.TempDir(), "master.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Conn.Close() })
	repo.Init(db, db.Engine.Dialect())
	models, err := db.AIModel.ListAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defaults := map[string][]string{}
	for _, m := range models {
		if v, known := llm.VendorOf(m.Provider); !known || v.ModelsTyped {
			t.Errorf("型号 %s 的厂商 %q 没有登记，或写明了型号由人填", m.Model, m.Provider)
		}
		if m.IsDefault {
			defaults[m.Provider] = append(defaults[m.Provider], m.Model)
		}
	}
	for _, v := range llm.Vendors() {
		if v.ModelsTyped {
			if v.DefaultModel != "" {
				t.Errorf("%s 的型号由人填，不该有默认的 %q", v.ID, v.DefaultModel)
			}
			continue
		}
		seeded := defaults[v.ID]
		if len(seeded) != 1 || v.DefaultModel != "" && seeded[0] != v.DefaultModel {
			t.Errorf("%s：型号目录（store/database/sqlite/seed.go）里标成默认的是 %v，应正好一个；说明里写的是 %q", v.ID, seeded, v.DefaultModel)
		}
	}
}
