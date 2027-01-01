package channels

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"text/template"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/notify/channel"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 每一种的说明都写全了，列出来的先后不重
func TestChannels_Described(t *testing.T) {
	places := map[int]string{}
	for _, d := range channel.Descriptions() {
		if d.Order == 0 || d.Format == "" {
			t.Errorf("%s 的说明没写全：Order=%d Format=%q", d.Type, d.Order, d.Format)
		}
		if other := places[d.Order]; other != "" {
			t.Errorf("%s 与 %s 都排第 %d", d.Type, other, d.Order)
		}
		places[d.Order] = d.Type
		for layout, text := range map[string]string{"一条": d.Single, "几条": d.Group} {
			if _, err := template.New(d.Type).Parse(text); err != nil {
				t.Errorf("%s %s的模板：%v", d.Type, layout, err)
			}
		}
	}
	if len(places) < 2 {
		t.Fatalf("只登记了 %v", places)
	}
}

// 各种渠道都要过的：必填时没填要拒绝、修改时没填是保持原值；没有配置时写得出存库的样子、给得出接口的样子，
// 发的时候说得出缺什么（两处接口的短码都有），没有要遮掉的串
func TestChannels_WithoutConfig(t *testing.T) {
	ready := &database.NotifySMTP{Host: "smtp.example.com", Port: 587, User: "ops@example.com", Password: "placeholder-password"}
	for _, d := range channel.Descriptions() {
		t.Run(d.Type, func(t *testing.T) {
			req := &model.NotifyReceiverRequest{Name: "ops", Type: d.Type}
			if err := channel.ValidateReceiver(req, true); !errors.Is(err, model.ErrInvalidNotifyInput) {
				t.Errorf("新建时没填配置，应拒绝：%v", err)
			}
			if err := channel.ValidateReceiver(req, false); err != nil {
				t.Errorf("修改时没填 = 保持原值：%v", err)
			}
			receiver := &database.NotifyReceiver{Type: d.Type}
			channel.MergeConfig(receiver, req)
			var stored map[string]any
			if err := json.Unmarshal([]byte(receiver.Config), &stored); err != nil || len(stored) == 0 {
				t.Errorf("存库的样子应是一个对象（%d 项）：%v", len(stored), err)
			}
			for _, config := range []database.NotifyReceiverConfig{"", receiver.Config, `{"`, `5`} {
				r := &database.NotifyReceiver{Type: d.Type, Config: config}
				var missing *channel.MissingConfig
				if _, err := channel.NewReceiverNotifier(r, ready); !errors.As(err, &missing) || !errors.Is(err, channel.ErrReceiverConfigIncomplete) {
					t.Errorf("没有配置，应说缺什么：%v", err)
				} else if missing.Text == "" || missing.Problem == "" || missing.State == "" {
					t.Errorf("缺什么没写全：%+v", *missing)
				}
				if got := channel.ReceiverSecrets(r); len(got) > 0 {
					t.Errorf("没有配置却有 %d 个要遮的串", len(got))
				}
				var item, empty model.NotifyReceiver
				if channel.ShowConfig(r, &item); item == empty {
					t.Error("接口里没有它那一段")
				}
			}
		})
	}
}

// 规格里接收人的种类与登记的一样
func TestChannels_SpecEnums(t *testing.T) {
	spec, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{}
	for _, d := range channel.Descriptions() {
		want = append(want, d.Type)
	}
	slices.Sort(want)
	for _, schema := range []string{"NotifyReceiver", "NotifyOutlineReceiver", "NotifyReceiverRef"} {
		got := []string{}
		if s := spec.Components.Schemas[schema]; s != nil && s.Value.Properties["type"] != nil {
			for _, v := range s.Value.Properties["type"].Value.Enum {
				got = append(got, v.(string))
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s.type：规格 %v，登记的 %v", schema, got, want)
		}
	}
}
