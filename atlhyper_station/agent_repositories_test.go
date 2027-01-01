package atlhyper_station

import (
	"reflect"
	"testing"
)

// 哪一类没接上，采集那一类时就会崩：每一类都要有
func TestNewKindRepositories_EveryKindWired(t *testing.T) {
	kinds := reflect.ValueOf(newKindRepositories(nil))
	for i := range kinds.NumField() {
		if kinds.Field(i).IsNil() {
			t.Errorf("%s 没接上", kinds.Type().Field(i).Name)
		}
	}
}
