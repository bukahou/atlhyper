package model

import (
	"reflect"
	"testing"
)

func TestDistinguishSameNames(t *testing.T) {
	ids := []ServiceIdentity{
		{Name: "gateway", Namespace: "shop", Environment: "prod"},
		{Name: "library", Namespace: "shop-dev", Environment: "dev"},
		{Name: "library", Namespace: "shop", Environment: "prod"},
		{Name: "cart", Namespace: "shop", Environment: ""},
		{Name: "cart", Namespace: "shop-b", Environment: ""},
		{Name: "pay", Namespace: "a", Environment: "dev"},
		{Name: "pay", Namespace: "b", Environment: "dev"},
		{Name: "pay", Namespace: "b", Environment: "prod"},
	}
	got := DistinguishSameNames(ids)
	want := []string{"", DistinguishEnvironment, DistinguishEnvironment, DistinguishNamespace, DistinguishNamespace,
		DistinguishNamespace, DistinguishBoth, DistinguishEnvironment}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}
