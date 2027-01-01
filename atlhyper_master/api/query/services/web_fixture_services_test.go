package services

import (
	"testing"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/apm"
)

type fixture struct {
	directory *model.ServiceDirectoryView
	graph     *model.ServiceMapView
	list      *model.ServiceListView
}

// fixtureViews 样例里几个应用在服务页上的样子（样例见 querytest.Shops）
func fixtureViews(t *testing.T, trouble bool) fixture {
	t.Helper()
	snap, eng, c := querytest.Shops(t, trouble)
	q := NewServicesQuery(&querytest.MockStore{Snap: snap}, eng)
	q.Colors = c
	var out fixture
	var err error
	if out.directory, err = q.GetServiceDirectory(t.Context(), "c1"); err != nil {
		t.Fatal(err)
	}
	if out.graph, err = q.GetServiceMap(t.Context(), "c1", nil); err != nil {
		t.Fatal(err)
	}
	if out.list, err = q.ListServiceRows(t.Context(), "c1", nil, apm.ServiceScope{}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestWebFixtures_Services(t *testing.T) {
	calm, trouble := fixtureViews(t, false), fixtureViews(t, true)
	querytest.CheckWebFixtures(t, map[string]any{
		"directory": calm.directory, "map": calm.graph, "services": calm.list,
		"services-trouble": trouble.list, "directory-trouble": trouble.directory, "map-trouble": trouble.graph,
	})
}
