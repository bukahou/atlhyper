package query

import (
	"context"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// limitedChangeEvents 照查询给的条数取（最新的在前），像真的库那样
type limitedChangeEvents struct{ fakeChangeEvents }

func (f *limitedChangeEvents) List(_ context.Context, q database.ChangeEventQuery) ([]database.ChangeEvent, error) {
	f.calls++
	return f.rows[:min(q.Limit, len(f.rows))], nil
}

// releaseEvents 每隔 20 分钟一次发布，每次 components 个组件各差一分钟换到同一版
func releaseEvents(releases, components int) *limitedChangeEvents {
	f := &limitedChangeEvents{}
	for r := range releases {
		for i := range components {
			f.rows = append(f.rows, database.ChangeEvent{ID: fmt.Sprintf("r%d-c%d", r, i), Kind: "rollout", EntityKey: fmt.Sprintf("shop/deployment/shop-c%d", i), Source: "k8s", Origin: "argocd",
				At:     tq.Add(-time.Duration(r)*20*time.Minute - time.Duration(i)*time.Minute),
				Detail: fmt.Sprintf(`{"argoApp":"shop","images":[{"container":"app","from":"a/c%d:v%d","to":"a/c%d:v%d"}]}`, i, releases-r-1, i, releases-r)})
		}
	}
	f.total = int64(len(f.rows))
	return f
}

// 一行一行往前翻：每次发布正好一行、不缺组件、不重复，翻到头没有下一页
func TestListChangeRows_PagesByRelease(t *testing.T) {
	const releases, components = 30, 9
	events := releaseEvents(releases, components)
	q := NewChangeQuery(events, &fakeCommands{}, &fakeUsers{})
	in := model.ChangeListQuery{ClusterID: "c1", From: tq.Add(-24 * time.Hour), To: tq.Add(time.Hour), Limit: 7}
	got := []model.ChangeRow{}
	for {
		page, err := q.ListChangeRows(context.Background(), in)
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != releases*components {
			t.Fatalf("total 按条数算：%d", page.Total)
		}
		got = append(got, page.Rows...)
		if page.NextOffset == nil {
			break
		}
		if len(page.Rows) != in.Limit || *page.NextOffset != in.Offset+in.Limit {
			t.Fatalf("一页 %d 行，下一页从 %d 开始", len(page.Rows), *page.NextOffset)
		}
		in.Offset = *page.NextOffset
	}
	if len(got) != releases {
		t.Fatalf("共 %d 行，want %d", len(got), releases)
	}
	for i, row := range got {
		if row.ID != fmt.Sprintf("r%d-c0", i) || len(row.Items) != components || row.Release == nil || len(row.Release.Components) != components {
			t.Fatalf("第 %d 行 %s：%d 个组件，发布 %+v", i, row.ID, len(row.Items), row.Release)
		}
	}
}

func TestListChangeRows_NothingLeft(t *testing.T) {
	q := NewChangeQuery(releaseEvents(2, 2), &fakeCommands{}, &fakeUsers{})
	in := model.ChangeListQuery{ClusterID: "c1", From: tq.Add(-24 * time.Hour), To: tq.Add(time.Hour), Limit: 5, Offset: 9}
	page, err := q.ListChangeRows(context.Background(), in)
	if err != nil || page.Rows == nil || len(page.Rows) != 0 || page.NextOffset != nil {
		t.Fatalf("翻过头是空的一页：%+v %v", page, err)
	}
}
