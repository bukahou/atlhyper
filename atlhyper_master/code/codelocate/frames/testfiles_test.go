package frames

import "testing"

func TestIsTestFile(t *testing.T) {
	cases := map[string]bool{
		// 阳性
		"internal/checkout/api_test.go":                               true,
		"src/test/java/org/example/shop/CheckoutControllerTests.java": true,
		"service/src/test/kotlin/example/ShopTest.kt":                 true,
		"web/src/cart.test.ts":                                        true,
		"web/src/cart.spec.jsx":                                       true,
		"web/src/__tests__/cart.js":                                   true,
		"app/tests/test_cart.py":                                      true,
		"app/cart/test_api.py":                                        true,
		"app/cart/api_test.py":                                        true,
		"tests/conftest.py":                                           true,
		"src/test/resources/application.yml":                          true,
		// 阴性：同名片段出现在别处不算
		"internal/checkout/api.go":                           false,
		"internal/testdata/fixture.go":                       false,
		"src/main/java/org/example/shop/TestController.java": false,
		"web/src/contest.ts":                                 false,
		"web/src/latest.tsx":                                 false,
		"app/cart/attest.py":                                 false,
		"app/tests_util/cart.py":                             false,
		"docs/tests/readme.md":                               false,
	}
	for p, want := range cases {
		if got := IsTestFile(p); got != want {
			t.Errorf("%s：%v，应为 %v", p, got, want)
		}
	}
}
