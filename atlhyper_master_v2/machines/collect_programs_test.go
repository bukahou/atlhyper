package machines

import (
	"encoding/json"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
)

func TestCollect_Programs(t *testing.T) {
	on, off := Collect{Logs: LogsWarning, Files: []string{}}, Collect{Logs: LogsWarning, Files: []string{}, NoPrograms: true}
	read := func(kept string) Collect {
		t.Helper()
		var m Machine
		if err := m.readCollect(&database.Machine{Collect: kept}); err != nil {
			t.Fatal(err)
		}
		return m.Collect
	}
	if old := read(`{"logs":"warning","docker":false,"files":[]}`); old.NoPrograms || old.revision() != on.revision() {
		t.Errorf("早先登记的是读的，指纹也与没有关的一样：%+v", old)
	}
	if on.revision() == off.revision() || strings.Contains(on.plan().Encode(), "programs") || !strings.Contains(off.plan().Encode(), "\nprograms=off\n") {
		t.Errorf("开着 %q，关着 %q", on.plan().Encode(), off.plan().Encode())
	}
	kept, err := json.Marshal(off)
	if err != nil {
		t.Fatal(err)
	}
	if !read(string(kept)).NoPrograms {
		t.Errorf("关了的读回来是开着：%s", kept)
	}
}
