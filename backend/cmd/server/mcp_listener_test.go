package main

import "testing"

func TestMCPListenerAcceptsOnlyLocalDefaultOrExplicitContainerMapping(t *testing.T) {
	for _, trial := range []struct {
		addr      string
		container bool
		origin    string
		ok        bool
	}{
		{"", false, "", true},
		{"127.0.0.1:8081", false, "", true},
		{"[::1]:8081", false, "https://localhost:3000", true},
		{"0.0.0.0:8081", false, "", false},
		{"0.0.0.0:8081", true, "", true},
		{"0.0.0.0:8082", true, "", false},
		{"127.0.0.1:8081", false, "https://example.test", false},
		{"127.0.0.1:8081", false, "https://localhost/path", false},
	} {
		_, err := mcpListenerConfig(trial.addr, trial.container, trial.origin)
		if (err == nil) != trial.ok {
			t.Errorf("%+v: %v", trial, err)
		}
	}
}
