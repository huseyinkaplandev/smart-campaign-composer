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
	NewRouter(Dependencies{Segmenter: &fakeSegmenter{}, Composer: &fakeComposer{}})
}

func TestNewRouterPanicsWithoutSegmenter(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	defer func() {
		if recover() == nil {
			t.Fatal("NewRouter accepted a nil Segmenter")
		}
	}()
	NewRouter(Dependencies{Pool: pool, Composer: &fakeComposer{}})
}

func TestNewRouterPanicsWithoutComposer(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	defer func() {
		if recover() == nil {
			t.Fatal("NewRouter accepted a nil Composer")
		}
	}()
	NewRouter(Dependencies{Pool: pool, Segmenter: &fakeSegmenter{}})
}
