package writinglang

import (
	"context"
	"errors"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/atlhyper_master/store/database"
)

type memSettings struct{ rows map[string]*database.Setting }

func (m *memSettings) Get(_ context.Context, key string) (*database.Setting, error) {
	return m.rows[key], nil
}
func (m *memSettings) Set(_ context.Context, s *database.Setting) error {
	if m.rows == nil {
		m.rows = map[string]*database.Setting{}
	}
	m.rows[s.Key] = s
	return nil
}

// 没设过是中文；可选项由后端给；改成日文后读回日文、记下谁改的；不在可选项里的拒绝、原值不变
func TestWritingLanguageSettings(t *testing.T) {
	store := &memSettings{}
	s := NewWritingLanguageSettings(store)
	v, err := s.View(context.Background())
	if err != nil || v.Language != "zh" || v.Default != "zh" || !slices.Equal(v.Options, []string{"zh", "ja", "en"}) {
		t.Fatalf("默认：%+v %v", v, err)
	}
	v, err = s.Set(context.Background(), "ja", 7)
	if err != nil || v.Language != "ja" {
		t.Fatalf("改成日文：%+v %v", v, err)
	}
	if row := store.rows[settingKey]; row == nil || row.Value != `"ja"` || row.UpdatedBy != 7 {
		t.Errorf("库里：%+v", row)
	}
	if _, err := s.Set(context.Background(), "fr", 7); !errors.Is(err, model.ErrWritingLanguageInvalid) {
		t.Errorf("不在可选项里：%v", err)
	}
	if lang, _ := s.Current(context.Background()); lang != "ja" {
		t.Errorf("拒绝后原值不变：%s", lang)
	}
	store.rows[settingKey].Value = `"xx"`
	if _, err := s.Current(context.Background()); err == nil {
		t.Error("库里的值认不出时报错（调用方按默认语言写并留痕）")
	}
	if lang := s.Language(context.Background()); lang != wording.Chinese {
		t.Errorf("认不出时通知按默认语言写：%s", lang)
	}
	if _, err := s.Set(context.Background(), "en", 7); err != nil || s.Language(context.Background()) != wording.English {
		t.Errorf("改成英文之后通知用英文写：%v", err)
	}
}
