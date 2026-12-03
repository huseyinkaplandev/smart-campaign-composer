package main

import (
	"testing"
	"time"

	"smart-campaign-composer/backend/internal/mockprovider"
)

func TestLoadConfig(t *testing.T) {
	tests := map[string]struct {
		rate, latency string
		want          mockprovider.Config
		fails         bool
	}{
		"defaults":         {want: mockprovider.Config{ErrorRate: 0.1, Latency: 50 * time.Millisecond}},
		"set":              {rate: "0", latency: "0s", want: mockprovider.Config{}},
		"always fails":     {rate: "1", latency: "2s", want: mockprovider.Config{ErrorRate: 1, Latency: 2 * time.Second}},
		"rate over 1":      {rate: "1.1", fails: true},
		"negative rate":    {rate: "-0.1", fails: true},
		"rate NaN":         {rate: "NaN", fails: true},
		"rate text":        {rate: "often", fails: true},
		"latency unit":     {latency: "50", fails: true},
		"negative latency": {latency: "-1s", fails: true},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			values := map[string]string{"MOCK_PROVIDER_ERROR_RATE": test.rate, "MOCK_PROVIDER_LATENCY": test.latency}
			got, err := loadConfig(func(name string) string { return values[name] })
			if (err != nil) != test.fails {
				t.Fatalf("loadConfig error = %v, want error %v", err, test.fails)
			}
			if err == nil && got != test.want {
				t.Fatalf("loadConfig = %+v, want %+v", got, test.want)
			}
		})
	}
}
