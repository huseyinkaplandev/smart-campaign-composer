package httpapi

import "testing"

func TestNewRouterPanicsWithoutPool(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("NewRouter accepted a nil Pool")
		}
	}()
	NewRouter(Dependencies{})
}
