package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProbeHealth(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer ok.Close()
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer bad.Close()

	ctx := context.Background()
	for url, want := range map[string]string{
		ok.URL:                           "up",
		bad.URL:                          "down",
		"http://orchard-nowhere.invalid": "unknown",
	} {
		if got := probeHealth(ctx, url); got != want {
			t.Errorf("probeHealth(%s) = %s, want %s", url, got, want)
		}
	}
}
