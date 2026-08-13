package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestProbeDSHWeb_Up(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	if !probeDSHWeb(srv.URL) {
		t.Errorf("probeDSHWeb(%s) = false, want true", srv.URL)
	}
}

func TestProbeDSHWeb_AnyStatusCounts(t *testing.T) {
	for _, code := range []int{
		http.StatusOK,
		http.StatusMovedPermanently, // 301
		http.StatusFound,            // 302
		http.StatusUnauthorized,     // 401
		http.StatusForbidden,        // 403
		http.StatusNotFound,         // 404
		http.StatusInternalServerError,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
		}))
		if !probeDSHWeb(srv.URL) {
			t.Errorf("probeDSHWeb with status %d = false, want true", code)
		}
		srv.Close()
	}
}

func TestProbeDSHWeb_ConnectionRefused(t *testing.T) {
	// Grab a port that is definitely not listening.
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := dead.URL
	dead.Close()

	if probeDSHWeb(url) {
		t.Errorf("probeDSHWeb(%s) = true after server closed, want false", url)
	}
}

func TestProbeDSHWeb_SlowServerTimesOut(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(5 * time.Second) // much longer than the probe timeout
	}))
	defer srv.Close()

	start := time.Now()
	if probeDSHWeb(srv.URL) {
		t.Errorf("probeDSHWeb on slow server = true, want false")
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("probe took %v; expected quick timeout", elapsed)
	}
}
