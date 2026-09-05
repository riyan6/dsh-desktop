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

// TestProbeDSHWebDetailed_Classification verifies the three-way result:
// reachable, unauthorized (401) and dshUnauthorized (401 with dsh web's
// fixed auth message).
func TestProbeDSHWebDetailed_Classification(t *testing.T) {
	cases := []struct {
		name            string
		status          int
		body            string
		reachable       bool
		unauthorized    bool
		dshUnauthorized bool
	}{
		{
			name:      "ok",
			status:    http.StatusOK,
			body:      "hello",
			reachable: true,
		},
		{
			name:      "not found stays reachable only",
			status:    http.StatusNotFound,
			body:      "nope",
			reachable: true,
		},
		{
			name:            "dsh auth challenge",
			status:          http.StatusUnauthorized,
			body:            "dsh web authentication required; reopen the URL printed by dsh web.\n",
			reachable:       true,
			unauthorized:    true,
			dshUnauthorized: true,
		},
		{
			name:         "foreign 401 is not treated as dsh",
			status:       http.StatusUnauthorized,
			body:         "please log in to the admin panel",
			reachable:    true,
			unauthorized: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			got := probeDSHWebDetailed(srv.URL)
			if got.reachable != tc.reachable {
				t.Errorf("reachable = %v, want %v", got.reachable, tc.reachable)
			}
			if got.unauthorized != tc.unauthorized {
				t.Errorf("unauthorized = %v, want %v", got.unauthorized, tc.unauthorized)
			}
			if got.dshUnauthorized != tc.dshUnauthorized {
				t.Errorf("dshUnauthorized = %v, want %v", got.dshUnauthorized, tc.dshUnauthorized)
			}
		})
	}
}

func TestProbeDSHWebDetailed_DeadServer(t *testing.T) {
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := dead.URL
	dead.Close()

	if got := probeDSHWebDetailed(url); got.reachable {
		t.Errorf("probeDSHWebDetailed(%s) = reachable, want not reachable", url)
	}
}
