package main

import "testing"

func TestDefaultAdminAddr(t *testing.T) {
	for in, want := range map[string]string{
		"127.0.0.1:8787":  "127.0.0.1:8788",
		"127.0.0.1:8789":  "127.0.0.1:8790",
		"100.64.1.2:9000": "127.0.0.1:9001",
		":8787":           "127.0.0.1:8788",
		"bad":             DefaultAdminAddr,
	} {
		if got := defaultAdminAddr(in); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
}
