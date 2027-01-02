package wiring

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/self/config"
)

// 没给、给了登记过的都行；写错的启动就报错，说清可选的是哪几家
func TestCheckAISeed(t *testing.T) {
	vendors := llm.Vendors()
	if len(vendors) == 0 {
		t.Fatal("一家都没有登记")
	}
	if err := CheckAISeed(config.AISeed{}); err != nil {
		t.Errorf("没给时不查：%v", err)
	}
	wrong := CheckAISeed(config.AISeed{Provider: "antropic"})
	if wrong == nil {
		t.Fatal("写错的应报错")
	}
	for _, v := range vendors {
		if err := CheckAISeed(config.AISeed{Provider: v.ID}); (err != nil) != v.AddressRequired || err != nil && !strings.Contains(err.Error(), "MASTER_AI_SEED_BASE_URL") {
			t.Errorf("%s 没给地址：%v", v.ID, err)
		}
		if err := CheckAISeed(config.AISeed{Provider: v.ID, BaseURL: "http://llm.example.com"}); err != nil {
			t.Errorf("%s：%v", v.ID, err)
		}
		if !strings.Contains(wrong.Error(), v.ID) {
			t.Errorf("没说可选 %s：%v", v.ID, wrong)
		}
	}
	if !strings.Contains(wrong.Error(), "MASTER_AI_SEED_PROVIDER") || !strings.Contains(wrong.Error(), "antropic") {
		t.Errorf("要说清是哪一项、写的是什么：%v", wrong)
	}
}
