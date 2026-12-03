package httpapi

import (
	"testing"

	"smart-campaign-composer/backend/internal/store/storetest"
)

func TestNewRouterPanicsWithoutPool(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("NewRouter accepted a nil Pool")
		}
	}()
	NewRouter(Dependencies{Segmenter: &fakeSegmenter{}})
}

func TestNewRouterPanicsWithoutSegmenter(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	defer func() {
		if recover() == nil {
			t.Fatal("NewRouter accepted a nil Segmenter")
		}
	}()
	NewRouter(Dependencies{Pool: pool})
}
