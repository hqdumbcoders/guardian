package main

import (
	"bytes"
	"fmt"
	"hqdumbcoders/guardian/internal/config"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestHealthHandler(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		path       string
		wantStatus int
		wantBody   string
		wantAllow  string
	}{
		{
			name:       "GET returns OK",
			method:     "GET",
			path:       "/health",
			wantStatus: http.StatusOK,
			wantBody:   "OK",
			wantAllow:  "",
		},
		{
			name:       "POST returns Not Allowed",
			method:     "POST",
			path:       "/health",
			wantStatus: http.StatusMethodNotAllowed,
			wantBody:   "405 Not Allowed",
			wantAllow:  "GET",
		},
		{
			name:       "PUT returns Not Allowed",
			method:     "PUT",
			path:       "/health",
			wantStatus: http.StatusMethodNotAllowed,
			wantBody:   "405 Not Allowed",
			wantAllow:  "GET",
		},
		{
			name:       "PATCH returns Not Allowed",
			method:     "PATCH",
			path:       "/health",
			wantStatus: http.StatusMethodNotAllowed,
			wantBody:   "405 Not Allowed",
			wantAllow:  "GET",
		},
		{
			name:       "DELETE returns Not Allowed",
			method:     "DELETE",
			path:       "/health",
			wantStatus: http.StatusMethodNotAllowed,
			wantBody:   "405 Not Allowed",
			wantAllow:  "GET",
		},
		{
			name:       "unknown path",
			method:     "GET",
			path:       "/unknown",
			wantStatus: http.StatusNotFound,
			wantBody:   "404 page not found\n",
		},
	}

	cfg := config.Config{
		ErdtreeURL: "http://localhost:8001",
		GladosURL:  "http://localhost:8002",
	}

	mux, err := newRouter(cfg)
	if err != nil {
		t.Fatalf("failed to create router: %v", err)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(tt.method, tt.path, nil)
			recorder := httptest.NewRecorder()

			mux.ServeHTTP(recorder, request)

			if recorder.Code != tt.wantStatus {
				t.Errorf("method: %s, expected: %d, received: %d", tt.method, tt.wantStatus, recorder.Code)
			}

			if recorder.Body.String() != tt.wantBody {
				t.Errorf("method: %s, expected: %s, received: %s", tt.method, tt.wantBody, recorder.Body.String())
			}

			if recorder.Header().Get("Allow") != tt.wantAllow {
				t.Errorf("method: %s, expected: %s, received: %s", tt.method, tt.wantAllow, recorder.Header().Get("Allow"))
			}
		})

	}

}

func TestNewServer(t *testing.T) {
	cfg := config.Config{
		ErdtreeURL: "http://localhost:8001",
		GladosURL:  "http://localhost:8002",
	}

	serv, err := newServer(cfg)
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}

	request := httptest.NewRequest("GET", "/health", nil)
	recorder := httptest.NewRecorder()

	if serv.Handler == nil {
		t.Fatal("expected Handler to be non-nil")
	}

	serv.Handler.ServeHTTP(recorder, request)

	if serv.Addr != ":8000" {
		t.Errorf("expected: %s, received: %s", ":8000", serv.Addr)
	}

	if recorder.Code != http.StatusOK {
		t.Errorf("expected: %d, received: %d", http.StatusOK, recorder.Code)
	}

}

func TestNewServerLogsRoutingErrorsWithCorrelationID(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		path       string
		wantStatus int
	}{
		{"unknown route", http.MethodGet, "/api/v1/unknown", http.StatusNotFound},
		{"method not allowed", http.MethodPost, "/api/v1/products/42", http.StatusMethodNotAllowed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var (
				logBuffer bytes.Buffer
				found     bool
			)

			cfg := config.Config{
				ErdtreeURL: "http://localhost:8001",
				GladosURL:  "http://localhost:8002",
			}

			serv, err := newServer(cfg)
			if err != nil {
				t.Fatalf("failed to create server: %v", err)
			}

			request := httptest.NewRequest(
				tt.method,
				tt.path,
				nil,
			)
			recorder := httptest.NewRecorder()

			if serv.Handler == nil {
				t.Fatal("expected Handler to be non-nil")
			}

			loger := log.Writer()
			log.SetOutput(&logBuffer)
			t.Cleanup(func() { log.SetOutput(loger) })

			serv.Handler.ServeHTTP(recorder, request)

			status := fmt.Sprint("status=", tt.wantStatus)
			method := "method=" + tt.method
			path := "path=" + tt.path

			lines := strings.Split(logBuffer.String(), "\n")
			for _, line := range lines {

				_, tail, ok := strings.Cut(line, "correlation_id=")
				id, _, _ := strings.Cut(tail, ",")
				hasCorrelationID := ok && strings.TrimSpace(id) != ""

				if hasCorrelationID && strings.Contains(line, status) &&
					strings.Contains(line, method) && strings.Contains(line, path) {
					found = true
					break
				}
			}

			if !found {
				t.Errorf("missing log entry for %s %s with %d "+
					"and a non-empty correlation_id", tt.method, tt.path, tt.wantStatus)
			}

			if recorder.Code != tt.wantStatus {
				t.Errorf("expected: %d, received: %d", tt.wantStatus, recorder.Code)
			}
		})
	}

}

func TestParseUpstreamURL(t *testing.T) {
	tests := []struct {
		name    string
		rawURL  string
		wantErr bool
	}{
		{"valid HTTP", "http://glados:8002", false},
		{"valid HTTPS", "https://example.com", false},
		{"invalid scheme", "ftp://glados:8002", true},
		{"missing scheme", "glados:8002", true},
		{"empty host", "http:///users", true},
		{"malformed URL", "http://%zz", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target, err := parseUpstreamURL(tt.rawURL)

			if (err != nil) != tt.wantErr {
				t.Errorf("expected error: %t, got error: %t (%v)",
					tt.wantErr, err != nil, err)
			}

			if !tt.wantErr && target == nil {
				t.Fatal("expected non-nil URL, got nil")
			}

			if !tt.wantErr && target.String() != tt.rawURL {
				t.Errorf("expected: %q, received: %q", tt.rawURL, target.String())
			}

		})
	}

}

func TestNewRouterInvalidGladosURL(t *testing.T) {
	cfg := config.Config{
		ErdtreeURL: "http://erdtree:8001",
		GladosURL:  "ftp://glados:8002",
	}

	router, err := newRouter(cfg)
	if err == nil {
		t.Fatal("expected non-nil error, got nil")
	}

	if router != nil {
		t.Fatalf("expected nil router, got %v", router)
	}

	if !strings.Contains(err.Error(), "glados URL:") {
		t.Errorf("expected: %s, received: %q", "glados URL: ...", err.Error())
	}

}

func TestNewRouterInvalidErdtreeURL(t *testing.T) {
	cfg := config.Config{
		ErdtreeURL: "ftp://erdtree:8001",
		GladosURL:  "http://glados:8002",
	}

	router, err := newRouter(cfg)
	if err == nil {
		t.Fatal("expected non-nil error, got nil")
	}

	if router != nil {
		t.Fatalf("expected nil router, got %v", router)
	}

	if !strings.Contains(err.Error(), "erdtree URL:") {
		t.Errorf("expected: %s, received: %q", "erdtree URL: ...", err.Error())
	}

}

func newTestAccessToken(t *testing.T, secret string, role string) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"exp":  time.Now().Add(8 * time.Minute).Unix(),
		"sub":  "550e8400-e29b-41d4-a716-446655440000",
		"role": role,
		"type": "access",
	})

	tokenJWT, err := token.SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("failed to sign JWT: %v", err)
	}

	return tokenJWT
}

func TestNewRouterAllowsProductAndSlotReadForBothRoles(t *testing.T) {
	tests := []struct {
		path string
		role string
	}{
		{"/api/v1/products", "client"},
		{"/api/v1/products/42", "client"},
		{"/api/v1/slots", "client"},
		{"/api/v1/slots/42", "client"},
		{"/api/v1/products", "master"},
		{"/api/v1/products/42", "master"},
		{"/api/v1/slots", "master"},
		{"/api/v1/slots/42", "master"},
	}

	for _, tt := range tests {
		t.Run(tt.path+"_"+tt.role, func(t *testing.T) {
			var upstreamRequests atomic.Int32
			erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

				upstreamRequests.Add(1)

				w.WriteHeader(http.StatusOK)
			}))
			defer erdtree.Close()

			cfg := config.Config{
				ErdtreeURL:        erdtree.URL,
				GladosURL:         "http://glados:8002",
				AccessTokenSecret: "guardian-test-access-token-secret",
			}

			router, err := newRouter(cfg)
			if err != nil {
				t.Fatal(err)
			}

			request := httptest.NewRequest(
				http.MethodGet,
				tt.path,
				nil,
			)
			token := newTestAccessToken(t, cfg.AccessTokenSecret, tt.role)
			request.Header.Set("Authorization", "Bearer "+token)
			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusOK {
				t.Errorf("expected: %d, received: %d", http.StatusOK, recorder.Code)
			}

			if upstreamRequests.Load() != 1 {
				t.Errorf("ERDTREE received %d requests, want 1", upstreamRequests.Load())
			}
		})
	}
}

func TestNewRouterGetProductByID(t *testing.T) {
	var (
		logBuffer bytes.Buffer
		found     bool
	)

	erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", r.Method)
		}

		if r.URL.Path != "/api/v1/products/42" {
			t.Errorf("expected /api/v1/products/42, got %s", r.URL.Path)
		}

		w.WriteHeader(http.StatusOK)
		w.Write([]byte("erdtree response"))
	}))
	defer erdtree.Close()

	cfg := config.Config{
		ErdtreeURL:        erdtree.URL,
		GladosURL:         "http://glados:8002",
		AccessTokenSecret: "guardian-test-access-token-secret",
	}

	router, err := newRouter(cfg)
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/products/42",
		nil,
	)
	token := newTestAccessToken(t, cfg.AccessTokenSecret, "client")
	request.Header.Set("Authorization", "Bearer "+token)
	recorder := httptest.NewRecorder()

	loger := log.Writer()
	log.SetOutput(&logBuffer)
	t.Cleanup(func() { log.SetOutput(loger) })

	router.ServeHTTP(recorder, request)

	lines := strings.Split(logBuffer.String(), "\n")
	for _, line := range lines {
		if strings.Contains(line, "upstream=erdtree") && strings.Contains(line, "status=200") {
			found = true
			break
		}
	}

	if !found {
		t.Errorf("expected: %s, received: %s", "upstream=erdtree", logBuffer.String())
	}

	if recorder.Code != http.StatusOK {
		t.Errorf("expected: %d, received: %d", http.StatusOK, recorder.Code)
	}

	if recorder.Body.String() != "erdtree response" {
		t.Errorf("expected: erdtree response, received: %s", recorder.Body.String())
	}

}

func TestNewRouterProductRouteRejections(t *testing.T) {
	tests := []struct {
		method     string
		path       string
		wantStatus int
	}{
		{"POST", "/api/v1/products/42", http.StatusMethodNotAllowed},
		{"GET", "/api/v1/products/42/details", http.StatusNotFound},
	}

	cfg := config.Config{
		ErdtreeURL: "http://erdtree:8001",
		GladosURL:  "http://glados:8002",
	}

	router, err := newRouter(cfg)
	if err != nil {
		t.Fatal(err)
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			request := httptest.NewRequest(tt.method, tt.path, nil)
			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, request)

			if recorder.Code != tt.wantStatus {
				t.Errorf("method: %s, expected: %d, received: %d", tt.method, tt.wantStatus, recorder.Code)
			}

		})
	}
}

func TestNewRouterCreateProduct(t *testing.T) {
	erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}

		if r.URL.Path != "/api/v1/products" {
			t.Errorf("expected /api/v1/products, got %s", r.URL.Path)
		}

		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("expected application/json, got %s", r.Header.Get("Content-Type"))
		}

		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}

		if string(body) != `{"name":"Massage"}` {
			t.Errorf("expected %s, got %s", `{"name":"Massage"}`, string(body))
		}

		w.WriteHeader(http.StatusCreated)
	}))
	defer erdtree.Close()

	cfg := config.Config{
		ErdtreeURL:        erdtree.URL,
		GladosURL:         "http://glados:8002",
		AccessTokenSecret: "guardian-test-access-token-secret",
	}

	router, err := newRouter(cfg)
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/products",
		strings.NewReader(`{"name":"Massage"}`),
	)
	token := newTestAccessToken(t, cfg.AccessTokenSecret, "master")
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")

	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusCreated {
		t.Errorf("expected: %d, received: %d", http.StatusCreated, recorder.Code)
	}

}

func TestNewRouterRejectsProductMutationsForClient(t *testing.T) {
	tests := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/v1/products"},
		{http.MethodPut, "/api/v1/products/42"},
		{http.MethodPatch, "/api/v1/products/42"},
		{http.MethodDelete, "/api/v1/products/42"},
	}

	for _, tt := range tests {
		t.Run(tt.method, func(t *testing.T) {
			var upstreamRequests atomic.Int32
			erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

				upstreamRequests.Add(1)

				w.WriteHeader(http.StatusCreated)
			}))
			defer erdtree.Close()

			cfg := config.Config{
				ErdtreeURL:        erdtree.URL,
				GladosURL:         "http://glados:8002",
				AccessTokenSecret: "guardian-test-access-token-secret",
			}

			router, err := newRouter(cfg)
			if err != nil {
				t.Fatal(err)
			}

			request := httptest.NewRequest(
				tt.method,
				tt.path,
				nil,
			)
			token := newTestAccessToken(t, cfg.AccessTokenSecret, "client")
			request.Header.Set("Authorization", "Bearer "+token)
			request.Header.Set("X-User-Role", "master") // Attempt to override role to master
			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusForbidden {
				t.Errorf("expected: %d, received: %d", http.StatusForbidden, recorder.Code)
			}

			if upstreamRequests.Load() != 0 {
				t.Errorf("ERDTREE received %d requests, want 0", upstreamRequests.Load())
			}
		})
	}
}

func TestNewRouterDeleteProduct(t *testing.T) {
	erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Errorf("expected DELETE, got %s", r.Method)
		}

		if r.URL.Path != "/api/v1/products/42" {
			t.Errorf("expected /api/v1/products/42, got %s", r.URL.Path)
		}

		w.WriteHeader(http.StatusNoContent)
	}))
	defer erdtree.Close()

	cfg := config.Config{
		ErdtreeURL:        erdtree.URL,
		GladosURL:         "http://glados:8002",
		AccessTokenSecret: "guardian-test-access-token-secret",
	}

	router, err := newRouter(cfg)
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(
		http.MethodDelete,
		"/api/v1/products/42",
		nil,
	)
	token := newTestAccessToken(t, cfg.AccessTokenSecret, "master")
	request.Header.Set("Authorization", "Bearer "+token)
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Errorf("expected: %d, received: %d", http.StatusNoContent, recorder.Code)
	}

	if recorder.Body.String() != "" {
		t.Errorf("expected: empty body, received: %s", recorder.Body.String())
	}

}

func TestNewRouterUpdateProduct(t *testing.T) {
	tests := []struct {
		method string
		body   string
	}{
		{"PUT", `{"name":"Deep Tissue Massage"}`},
		{"PATCH", `{"name":"Relaxing Massage"}`},
	}

	for _, tt := range tests {
		t.Run(tt.method, func(t *testing.T) {
			erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tt.method {
					t.Errorf("expected %s, got %s", tt.method, r.Method)
				}

				if r.URL.Path != "/api/v1/products/42" {
					t.Errorf("expected /api/v1/products/42, got %s", r.URL.Path)
				}

				if r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("expected application/json, got %s", r.Header.Get("Content-Type"))
				}

				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}

				if string(body) != tt.body {
					t.Errorf("expected %s, got %s", tt.body, string(body))
				}

				w.WriteHeader(http.StatusOK)
			}))
			defer erdtree.Close()

			cfg := config.Config{
				ErdtreeURL:        erdtree.URL,
				GladosURL:         "http://glados:8002",
				AccessTokenSecret: "guardian-test-access-token-secret",
			}

			router, err := newRouter(cfg)
			if err != nil {
				t.Fatal(err)
			}

			request := httptest.NewRequest(
				tt.method,
				"/api/v1/products/42",
				strings.NewReader(tt.body),
			)
			token := newTestAccessToken(t, cfg.AccessTokenSecret, "master")
			request.Header.Set("Authorization", "Bearer "+token)
			request.Header.Set("Content-Type", "application/json")
			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusOK {
				t.Errorf("method: %s, expected: %d, received: %d", tt.method, http.StatusOK, recorder.Code)
			}

		})
	}
}

func TestNewRouterListSlots(t *testing.T) {
	erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", r.Method)
		}

		if r.URL.Path != "/api/v1/slots" {
			t.Errorf("expected /api/v1/slots, got %s", r.URL.Path)
		}

		if r.URL.RawQuery != "product_id=42" {
			t.Errorf("expected product_id=42, got %s", r.URL.RawQuery)
		}

		w.WriteHeader(http.StatusOK)
	}))
	defer erdtree.Close()

	cfg := config.Config{
		ErdtreeURL:        erdtree.URL,
		GladosURL:         "http://glados:8002",
		AccessTokenSecret: "guardian-test-access-token-secret",
	}

	router, err := newRouter(cfg)
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/slots?product_id=42",
		nil,
	)
	token := newTestAccessToken(t, cfg.AccessTokenSecret, "client")
	request.Header.Set("Authorization", "Bearer "+token)
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Errorf("expected: %d, received: %d", http.StatusOK, recorder.Code)
	}

}

func TestNewRouterGetSlotByID(t *testing.T) {
	erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", r.Method)
		}

		if r.URL.Path != "/api/v1/slots/42" {
			t.Errorf("expected /api/v1/slots/42, got %s", r.URL.Path)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"id":42}`))
	}))
	defer erdtree.Close()

	cfg := config.Config{
		ErdtreeURL:        erdtree.URL,
		GladosURL:         "http://glados:8002",
		AccessTokenSecret: "guardian-test-access-token-secret",
	}

	router, err := newRouter(cfg)
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/slots/42",
		nil,
	)
	token := newTestAccessToken(t, cfg.AccessTokenSecret, "client")
	request.Header.Set("Authorization", "Bearer "+token)
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Errorf("expected: %d, received: %d", http.StatusOK, recorder.Code)
	}

	if recorder.Result().Header.Get("Content-Type") != "application/json" {
		t.Errorf("expected application/json, got %s", recorder.Result().Header.Get("Content-Type"))
	}

}

func TestNewRouterCreateSlotsUpstreamError(t *testing.T) {
	erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}

		if r.URL.Path != "/api/v1/slots" {
			t.Errorf("expected /api/v1/slots, got %s", r.URL.Path)
		}

		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte("invalid slot data"))
	}))
	defer erdtree.Close()

	cfg := config.Config{
		ErdtreeURL:        erdtree.URL,
		GladosURL:         "http://glados:8002",
		AccessTokenSecret: "guardian-test-access-token-secret",
	}

	router, err := newRouter(cfg)
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/slots",
		strings.NewReader("{}"),
	)
	token := newTestAccessToken(t, cfg.AccessTokenSecret, "master")
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Errorf("expected: %d, received: %d", http.StatusBadRequest, recorder.Code)
	}

	if recorder.Body.String() != "invalid slot data" {
		t.Errorf("expected: invalid slot data, received: %s", recorder.Body.String())
	}

}

func TestNewRouterSlotByIDMutations(t *testing.T) {
	tests := []string{
		"PATCH",
		"DELETE",
	}

	for _, tt := range tests {
		t.Run(tt, func(t *testing.T) {
			erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tt {
					t.Errorf("expected %s, got %s", tt, r.Method)
				}

				if r.URL.Path != "/api/v1/slots/42" {
					t.Errorf("expected /api/v1/slots/42, got %s", r.URL.Path)
				}

				w.Header().Set("X-Test-Upstream", "erdtree")
				w.WriteHeader(http.StatusNoContent)
			}))
			defer erdtree.Close()

			cfg := config.Config{
				ErdtreeURL:        erdtree.URL,
				GladosURL:         "http://glados:8002",
				AccessTokenSecret: "guardian-test-access-token-secret",
			}

			router, err := newRouter(cfg)
			if err != nil {
				t.Fatal(err)
			}

			request := httptest.NewRequest(
				tt,
				"/api/v1/slots/42",
				nil,
			)
			token := newTestAccessToken(t, cfg.AccessTokenSecret, "master")
			request.Header.Set("Authorization", "Bearer "+token)
			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusNoContent {
				t.Errorf("method: %s, expected: %d, received: %d", tt, http.StatusNoContent, recorder.Code)
			}

			if recorder.Result().Header.Get("X-Test-Upstream") != "erdtree" {
				t.Errorf("expected X-Test-Upstream: erdtree, got %s", recorder.Result().Header.Get("X-Test-Upstream"))
			}

		})
	}
}

func TestNewRouterRejectsSlotMutationsForClient(t *testing.T) {
	tests := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/v1/slots"},
		{http.MethodPatch, "/api/v1/slots/42"},
		{http.MethodDelete, "/api/v1/slots/42"},
	}

	for _, tt := range tests {
		t.Run(tt.method, func(t *testing.T) {
			var upstreamRequests atomic.Int32
			erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

				upstreamRequests.Add(1)

				w.WriteHeader(http.StatusCreated)
			}))
			defer erdtree.Close()

			cfg := config.Config{
				ErdtreeURL:        erdtree.URL,
				GladosURL:         "http://glados:8002",
				AccessTokenSecret: "guardian-test-access-token-secret",
			}

			router, err := newRouter(cfg)
			if err != nil {
				t.Fatal(err)
			}

			request := httptest.NewRequest(
				tt.method,
				tt.path,
				nil,
			)
			token := newTestAccessToken(t, cfg.AccessTokenSecret, "client")
			request.Header.Set("Authorization", "Bearer "+token)
			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusForbidden {
				t.Errorf("expected: %d, received: %d", http.StatusForbidden, recorder.Code)
			}

			if upstreamRequests.Load() != 0 {
				t.Errorf("ERDTREE received %d requests, want 0", upstreamRequests.Load())
			}
		})
	}
}

func TestNewRouterBookingRoutes(t *testing.T) {
	tests := []struct {
		method     string
		path       string
		role       string
		wantStatus int
	}{
		{"POST", "/api/v1/bookings", "client", http.StatusCreated},
		{"GET", "/api/v1/bookings/42", "client", http.StatusOK},
		{"DELETE", "/api/v1/bookings/42", "client", http.StatusNoContent},
		{"DELETE", "/api/v1/bookings/42", "master", http.StatusNoContent},
	}

	for _, tt := range tests {
		t.Run(tt.method+"_"+tt.role, func(t *testing.T) {
			erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tt.method {
					t.Errorf("expected %s, got %s", tt.method, r.Method)
				}

				if r.URL.Path != tt.path {
					t.Errorf("expected %s, got %s", tt.path, r.URL.Path)
				}

				w.Header().Set("X-Test-Upstream", "erdtree")
				w.WriteHeader(tt.wantStatus)
			}))
			defer erdtree.Close()

			cfg := config.Config{
				ErdtreeURL:        erdtree.URL,
				GladosURL:         "http://glados:8002",
				AccessTokenSecret: "guardian-test-access-token-secret",
			}

			router, err := newRouter(cfg)
			if err != nil {
				t.Fatal(err)
			}

			request := httptest.NewRequest(
				tt.method,
				tt.path,
				nil,
			)
			token := newTestAccessToken(t, cfg.AccessTokenSecret, tt.role)
			request.Header.Set("Authorization", "Bearer "+token)
			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, request)

			if recorder.Code != tt.wantStatus {
				t.Errorf("method: %s, expected: %d, received: %d", tt.method, tt.wantStatus, recorder.Code)
			}

			if recorder.Result().Header.Get("X-Test-Upstream") != "erdtree" {
				t.Errorf("expected X-Test-Upstream: erdtree, got %s", recorder.Result().Header.Get("X-Test-Upstream"))
			}

		})
	}
}

func TestNewRouterRejectsBookingCreationAndReadForMaster(t *testing.T) {
	tests := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/v1/bookings"},
		{http.MethodGet, "/api/v1/bookings/42"},
	}

	for _, tt := range tests {
		t.Run(tt.method, func(t *testing.T) {
			var upstreamRequests atomic.Int32
			erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

				upstreamRequests.Add(1)

				w.WriteHeader(http.StatusCreated)
			}))
			defer erdtree.Close()

			cfg := config.Config{
				ErdtreeURL:        erdtree.URL,
				GladosURL:         "http://glados:8002",
				AccessTokenSecret: "guardian-test-access-token-secret",
			}

			router, err := newRouter(cfg)
			if err != nil {
				t.Fatal(err)
			}

			request := httptest.NewRequest(
				tt.method,
				tt.path,
				nil,
			)
			token := newTestAccessToken(t, cfg.AccessTokenSecret, "master")
			request.Header.Set("Authorization", "Bearer "+token)
			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusForbidden {
				t.Errorf("expected: %d, received: %d", http.StatusForbidden, recorder.Code)
			}

			if upstreamRequests.Load() != 0 {
				t.Errorf("ERDTREE received %d requests, want 0", upstreamRequests.Load())
			}
		})
	}
}

func TestNewRouterGladosPostRoutes(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		path       string
		wantStatus int
	}{
		{"register", "POST", "/api/v1/users", http.StatusCreated},
		{"login", "POST", "/api/v1/auth/login", http.StatusOK},
		{"logout", "POST", "/api/v1/auth/logout", http.StatusNoContent},
		{"refresh", "POST", "/api/v1/auth/refresh", http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			glados := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tt.method {
					t.Errorf("expected %s, got %s", tt.method, r.Method)
				}

				if r.URL.Path != tt.path {
					t.Errorf("expected %s, got %s", tt.path, r.URL.Path)
				}

				if tt.name == "refresh" {
					if len(r.Header.Values("X-User-Id")) != 0 {
						t.Errorf("expected no X-User-Id header, got %v", r.Header.Values("X-User-Id"))
					}
					if len(r.Header.Values("X-User-Role")) != 0 {
						t.Errorf("expected no X-User-Role header, got %v", r.Header.Values("X-User-Role"))
					}
				}

				w.Header().Set("X-Test-Upstream", "glados")
				w.WriteHeader(tt.wantStatus)
			}))
			defer glados.Close()

			cfg := config.Config{
				ErdtreeURL: "http://erdtree:8001",
				GladosURL:  glados.URL,
			}

			if tt.name == "logout" {
				cfg.AccessTokenSecret = "guardian-test-access-token-secret"
			}

			router, err := newRouter(cfg)
			if err != nil {
				t.Fatal(err)
			}

			request := httptest.NewRequest(
				tt.method,
				tt.path,
				nil,
			)

			if tt.name == "logout" {
				token := newTestAccessToken(t, cfg.AccessTokenSecret, "client")
				request.Header.Set("Authorization", "Bearer "+token)
			}

			if tt.name == "refresh" {
				request.Header.Set("X-User-Id", "550e8400-e29b-41d4-a716-446655440000")
				request.Header.Set("X-User-Role", "master")
			}

			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, request)

			if recorder.Code != tt.wantStatus {
				t.Errorf("name: %s, expected: %d, received: %d", tt.name, tt.wantStatus, recorder.Code)
			}

			if recorder.Result().Header.Get("X-Test-Upstream") != "glados" {
				t.Errorf("expected X-Test-Upstream: glados, got %s", recorder.Result().Header.Get("X-Test-Upstream"))
			}

		})
	}
}

func TestNewRouterGladosUserRoutes(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		path       string
		wantStatus int
	}{
		{"usersGet", "GET", "/api/v1/users/42", http.StatusOK},
		{"usersPatch", "PATCH", "/api/v1/users/42", http.StatusOK},
		{"usersDelete", "DELETE", "/api/v1/users/42", http.StatusNoContent},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			glados := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tt.method {
					t.Errorf("expected %s, got %s", tt.method, r.Method)
				}

				if r.URL.Path != tt.path {
					t.Errorf("expected %s, got %s", tt.path, r.URL.Path)
				}

				w.Header().Set("X-Test-Upstream", "glados")
				w.WriteHeader(tt.wantStatus)
			}))
			defer glados.Close()

			cfg := config.Config{
				ErdtreeURL:        "http://erdtree:8001",
				GladosURL:         glados.URL,
				AccessTokenSecret: "guardian-test-access-token-secret",
			}

			router, err := newRouter(cfg)
			if err != nil {
				t.Fatal(err)
			}

			request := httptest.NewRequest(
				tt.method,
				tt.path,
				nil,
			)
			token := newTestAccessToken(t, cfg.AccessTokenSecret, "client")
			request.Header.Set("Authorization", "Bearer "+token)
			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, request)

			if recorder.Code != tt.wantStatus {
				t.Errorf("name: %s, expected: %d, received: %d", tt.name, tt.wantStatus, recorder.Code)
			}

			if recorder.Result().Header.Get("X-Test-Upstream") != "glados" {
				t.Errorf("expected X-Test-Upstream: glados, got %s", recorder.Result().Header.Get("X-Test-Upstream"))
			}

		})
	}
}

func TestNewRouterForwardsAuthorization(t *testing.T) {
	var (
		logBuffer bytes.Buffer
		found     bool
	)

	const secret = "guardian-test-access-token-secret"
	token := newTestAccessToken(t, secret, "client")
	wantAuthorization := "Bearer " + token

	glados := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		if r.Header.Get("Authorization") != wantAuthorization {
			t.Errorf("expected %s, got %s", wantAuthorization, r.Header.Get("Authorization"))
		}

		w.WriteHeader(http.StatusOK)
	}))
	defer glados.Close()

	cfg := config.Config{
		ErdtreeURL:        "http://erdtree:8001",
		GladosURL:         glados.URL,
		AccessTokenSecret: secret,
	}

	router, err := newRouter(cfg)
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(
		"GET",
		"/api/v1/users/42",
		nil,
	)
	request.Header.Set("Authorization", wantAuthorization)
	recorder := httptest.NewRecorder()

	loger := log.Writer()
	log.SetOutput(&logBuffer)
	t.Cleanup(func() { log.SetOutput(loger) })

	router.ServeHTTP(recorder, request)

	lines := strings.Split(logBuffer.String(), "\n")
	for _, line := range lines {
		if strings.Contains(line, "upstream=glados") && strings.Contains(line, "status=200") &&
			strings.Contains(line, "method=GET") && strings.Contains(line, "path=/api/v1/users/42") {
			found = true
			break
		}
	}

	if strings.Contains(logBuffer.String(), token) {
		t.Errorf("Authorization token leaked into Guardian logs")
	}

	if !found {
		t.Errorf("missing log entry for GET /api/v1/users/42 (upstream=glados, status=200)")
	}

	if recorder.Code != http.StatusOK {
		t.Errorf("expected: %d, received: %d", http.StatusOK, recorder.Code)
	}

}

func TestNewRouterForwardsLoginBodyWithoutLoggingPassword(t *testing.T) {
	var (
		logBuffer bytes.Buffer
		found     bool
	)

	glados := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("expected application/json, got %s", r.Header.Get("Content-Type"))
		}

		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}

		if string(body) != `{"password":"test-login-password"}` {
			t.Errorf("expected %s, got %s", `{"password":"test-login-password"}`, string(body))
		}

		w.WriteHeader(http.StatusOK)
	}))
	defer glados.Close()

	cfg := config.Config{
		ErdtreeURL: "http://erdtree:8001",
		GladosURL:  glados.URL,
	}

	router, err := newRouter(cfg)
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/auth/login",
		strings.NewReader(`{"password":"test-login-password"}`),
	)
	request.Header.Set("Content-Type", "application/json")

	recorder := httptest.NewRecorder()

	loger := log.Writer()
	log.SetOutput(&logBuffer)
	t.Cleanup(func() { log.SetOutput(loger) })

	router.ServeHTTP(recorder, request)

	lines := strings.Split(logBuffer.String(), "\n")
	for _, line := range lines {
		if strings.Contains(line, "upstream=glados") && strings.Contains(line, "status=200") &&
			strings.Contains(line, "method=POST") && strings.Contains(line, "path=/api/v1/auth/login") {
			found = true
			break
		}
	}

	if strings.Contains(logBuffer.String(), "test-login-password") {
		t.Errorf("password should not be included in the log.")
	}

	if !found {
		t.Errorf("missing log entry for POST /api/v1/auth/login (upstream=glados, status=200)")
	}

	if recorder.Code != http.StatusOK {
		t.Errorf("expected: %d, received: %d", http.StatusOK, recorder.Code)
	}

}

func TestNewRouterForwardsBookingCreation(t *testing.T) {
	var (
		wantID   = "550e8400-e29b-41d4-a716-446655440000"
		wantRole = "client"
	)
	erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("expected application/json, got %s", r.Header.Get("Content-Type"))
		}

		ids := r.Header.Values("X-User-Id")
		if len(ids) != 1 || ids[0] != wantID {
			t.Errorf("expected X-User-Id header with value %s, got %v", wantID, ids)
		}

		roles := r.Header.Values("X-User-Role")
		if len(roles) != 1 || roles[0] != wantRole {
			t.Errorf("expected X-User-Role header with value %s, got %v", wantRole, roles)
		}

		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}

		if string(body) != `{"slot_id":42}` {
			t.Errorf("expected %s, got %s", `{"slot_id":42}`, string(body))
		}

		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"id":123,"slot_id":42}`))
	}))
	defer erdtree.Close()

	cfg := config.Config{
		ErdtreeURL:        erdtree.URL,
		GladosURL:         "http://glados:8002",
		AccessTokenSecret: "guardian-test-access-token-secret",
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"exp":  time.Now().Add(8 * time.Minute).Unix(),
		"sub":  wantID,
		"role": wantRole,
		"type": "access",
	})

	tokenJWT, err := token.SignedString([]byte(cfg.AccessTokenSecret))
	if err != nil {
		t.Fatalf("failed to sign JWT: %v", err)
	}

	router, err := newRouter(cfg)
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/bookings",
		strings.NewReader(`{"slot_id":42}`),
	)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+tokenJWT)
	request.Header.Set("X-User-Id", "650e8400-e29b-41d4-a716-446655440000")
	request.Header.Set("X-User-Role", "master")
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusCreated {
		t.Errorf("expected: %d, received: %d", http.StatusCreated, recorder.Code)
	}

	if recorder.Body.String() != `{"id":123,"slot_id":42}` {
		t.Errorf("expected: %s, received: %s", `{"id":123,"slot_id":42}`, recorder.Body.String())
	}

}

func TestNewRouterRejectsBookingCreationWithoutAccessToken(t *testing.T) {
	var countPostReq atomic.Int32
	erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		countPostReq.Add(1)

		w.WriteHeader(http.StatusCreated)
	}))
	defer erdtree.Close()

	cfg := config.Config{
		ErdtreeURL: erdtree.URL,
		GladosURL:  "http://glados:8002",
	}

	router, err := newRouter(cfg)
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/bookings",
		strings.NewReader(`{"slot_id":42}`),
	)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("expected: %d, received: %d", http.StatusUnauthorized, recorder.Code)
	}

	if countPostReq.Load() != 0 {
		t.Errorf("ERDTREE received %d POST requests, want 0", countPostReq.Load())
	}

}

func TestNewRouterRejectsBookingReadWithoutAccessToken(t *testing.T) {
	var countPostReq atomic.Int32
	erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		countPostReq.Add(1)

		w.WriteHeader(http.StatusOK)
	}))
	defer erdtree.Close()

	cfg := config.Config{
		ErdtreeURL: erdtree.URL,
		GladosURL:  "http://glados:8002",
	}

	router, err := newRouter(cfg)
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/bookings/42",
		nil,
	)
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("expected: %d, received: %d", http.StatusUnauthorized, recorder.Code)
	}

	if countPostReq.Load() != 0 {
		t.Errorf("ERDTREE received %d GET requests, want 0", countPostReq.Load())
	}

}

func TestNewRouterRejectsProtectedRoutesWithoutAccessToken(t *testing.T) {
	tests := []struct {
		name string
		path string
	}{
		{"get_product_by_id", "/api/v1/products/42"},
		{"get_slot_by_id", "/api/v1/slots/42"},
		{"get_user_by_id", "/api/v1/users/42"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var upstreamCalls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

				upstreamCalls.Add(1)

				w.WriteHeader(http.StatusOK)
			}))
			defer server.Close()

			cfg := config.Config{
				ErdtreeURL: server.URL,
				GladosURL:  server.URL,
			}

			router, err := newRouter(cfg)
			if err != nil {
				t.Fatal(err)
			}

			request := httptest.NewRequest(
				http.MethodGet,
				tt.path,
				nil,
			)
			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusUnauthorized {
				t.Errorf("expected: %d, received: %d", http.StatusUnauthorized, recorder.Code)
			}

			if upstreamCalls.Load() != 0 {
				t.Errorf("upstream received %d GET requests, want 0", upstreamCalls.Load())
			}

		})
	}

}

func TestNewRouterRejectsBookingCreationWithInvalidAccessToken(t *testing.T) {
	var (
		countPostReq atomic.Int32
		logBuffer    bytes.Buffer
	)
	erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		countPostReq.Add(1)

		w.WriteHeader(http.StatusCreated)
	}))
	defer erdtree.Close()

	cfg := config.Config{
		ErdtreeURL:        erdtree.URL,
		GladosURL:         "http://glados:8002",
		AccessTokenSecret: "guardian-test-access-token-secret",
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"exp":  time.Now().Add(8 * time.Minute).Unix(),
		"sub":  "550e8400-e29b-41d4-a716-446655440000",
		"role": "client",
		"type": "access",
	})

	tokenJWT, err := token.SignedString([]byte("other-test-access-token-secret"))
	if err != nil {
		t.Fatalf("failed to sign JWT: %v", err)
	}

	router, err := newRouter(cfg)
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/bookings",
		strings.NewReader(`{"slot_id":42}`),
	)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+tokenJWT)
	recorder := httptest.NewRecorder()

	loger := log.Writer()
	log.SetOutput(&logBuffer)
	t.Cleanup(func() { log.SetOutput(loger) })

	router.ServeHTTP(recorder, request)

	if strings.Contains(logBuffer.String(), tokenJWT) {
		t.Errorf("Authorization token leaked into Guardian logs")
	}

	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("expected: %d, received: %d", http.StatusUnauthorized, recorder.Code)
	}

	if countPostReq.Load() != 0 {
		t.Errorf("ERDTREE received %d POST requests, want 0", countPostReq.Load())
	}

}

func TestNewRouterRejectsBookingCreationWithExpiredAccessToken(t *testing.T) {
	var countPostReq atomic.Int32
	erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		countPostReq.Add(1)

		w.WriteHeader(http.StatusCreated)
	}))
	defer erdtree.Close()

	cfg := config.Config{
		ErdtreeURL:        erdtree.URL,
		GladosURL:         "http://glados:8002",
		AccessTokenSecret: "guardian-test-access-token-secret",
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"exp":  time.Now().Add(-15 * time.Minute).Unix(),
		"sub":  "550e8400-e29b-41d4-a716-446655440000",
		"role": "client",
		"type": "access",
	})

	tokenJWT, err := token.SignedString([]byte(cfg.AccessTokenSecret))
	if err != nil {
		t.Fatalf("failed to sign JWT: %v", err)
	}

	router, err := newRouter(cfg)
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/bookings",
		strings.NewReader(`{"slot_id":42}`),
	)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+tokenJWT)
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("expected: %d, received: %d", http.StatusUnauthorized, recorder.Code)
	}

	if countPostReq.Load() != 0 {
		t.Errorf("ERDTREE received %d POST requests, want 0", countPostReq.Load())
	}

}

func TestNewRouterRejectsBookingCreationWithRefreshToken(t *testing.T) {
	var countPostReq atomic.Int32
	erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		countPostReq.Add(1)

		w.WriteHeader(http.StatusCreated)
	}))
	defer erdtree.Close()

	cfg := config.Config{
		ErdtreeURL:        erdtree.URL,
		GladosURL:         "http://glados:8002",
		AccessTokenSecret: "guardian-test-access-token-secret",
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"exp":  time.Now().Add(7 * 24 * time.Hour).Unix(),
		"sub":  "550e8400-e29b-41d4-a716-446655440000",
		"role": "client",
		"type": "refresh",
	})

	tokenJWT, err := token.SignedString([]byte(cfg.AccessTokenSecret))
	if err != nil {
		t.Fatalf("failed to sign JWT: %v", err)
	}

	router, err := newRouter(cfg)
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/bookings",
		strings.NewReader(`{"slot_id":42}`),
	)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+tokenJWT)
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("expected: %d, received: %d", http.StatusUnauthorized, recorder.Code)
	}

	if countPostReq.Load() != 0 {
		t.Errorf("ERDTREE received %d POST requests, want 0", countPostReq.Load())
	}

}

func TestNewRouterRejectsBookingCreationWithInvalidUserID(t *testing.T) {
	tests := []struct {
		name string
		sub  string
	}{
		{name: "invalid_format", sub: "not-a-uuid"},
		{name: "missing_sub"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var countPostReq atomic.Int32
			erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

				countPostReq.Add(1)

				w.WriteHeader(http.StatusCreated)
			}))
			defer erdtree.Close()

			cfg := config.Config{
				ErdtreeURL:        erdtree.URL,
				GladosURL:         "http://glados:8002",
				AccessTokenSecret: "guardian-test-access-token-secret",
			}

			claims := jwt.MapClaims{
				"exp":  time.Now().Add(8 * time.Minute).Unix(),
				"role": "client",
				"type": "access",
			}

			if tt.sub != "" {
				claims["sub"] = tt.sub
			}

			token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)

			tokenJWT, err := token.SignedString([]byte(cfg.AccessTokenSecret))
			if err != nil {
				t.Fatalf("failed to sign JWT: %v", err)
			}

			router, err := newRouter(cfg)
			if err != nil {
				t.Fatal(err)
			}

			request := httptest.NewRequest(
				http.MethodPost,
				"/api/v1/bookings",
				strings.NewReader(`{"slot_id":42}`),
			)
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Authorization", "Bearer "+tokenJWT)
			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusUnauthorized {
				t.Errorf("expected: %d, received: %d", http.StatusUnauthorized, recorder.Code)
			}

			if countPostReq.Load() != 0 {
				t.Errorf("ERDTREE received %d POST requests, want 0", countPostReq.Load())
			}
		})
	}
}

func TestNewRouterRejectsBookingCreationWithInvalidRole(t *testing.T) {
	var countPostReq atomic.Int32
	erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		countPostReq.Add(1)

		w.WriteHeader(http.StatusCreated)
	}))
	defer erdtree.Close()

	cfg := config.Config{
		ErdtreeURL:        erdtree.URL,
		GladosURL:         "http://glados:8002",
		AccessTokenSecret: "guardian-test-access-token-secret",
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"exp":  time.Now().Add(8 * time.Minute).Unix(),
		"sub":  "550e8400-e29b-41d4-a716-446655440000",
		"role": "unknown",
		"type": "access",
	})

	tokenJWT, err := token.SignedString([]byte(cfg.AccessTokenSecret))
	if err != nil {
		t.Fatalf("failed to sign JWT: %v", err)
	}

	router, err := newRouter(cfg)
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/bookings",
		strings.NewReader(`{"slot_id":42}`),
	)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+tokenJWT)
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("expected: %d, received: %d", http.StatusUnauthorized, recorder.Code)
	}

	if countPostReq.Load() != 0 {
		t.Errorf("ERDTREE received %d POST requests, want 0", countPostReq.Load())
	}

}

func TestNewRouterDoesNotRetryBookingCreation(t *testing.T) {
	var countPostReq atomic.Int32
	erdtree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("expected application/json, got %s", r.Header.Get("Content-Type"))
		}

		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}

		if string(body) != `{"slot_id":42}` {
			t.Errorf("expected %s, got %s", `{"slot_id":42}`, string(body))
		}

		countPostReq.Add(1)
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			t.Errorf("ERDTREE response writer %T does not implement http.Hijacker", w)
			return
		}

		conn, _, err := hijacker.Hijack()
		if err != nil {
			t.Errorf("hijack ERDTREE connection: %v", err)
			return
		}
		conn.Close()

	}))
	defer erdtree.Close()

	cfg := config.Config{
		ErdtreeURL:        erdtree.URL,
		GladosURL:         "http://glados:8002",
		AccessTokenSecret: "guardian-test-access-token-secret",
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"exp":  time.Now().Add(8 * time.Minute).Unix(),
		"sub":  "550e8400-e29b-41d4-a716-446655440000",
		"role": "client",
		"type": "access",
	})

	tokenJWT, err := token.SignedString([]byte(cfg.AccessTokenSecret))
	if err != nil {
		t.Fatalf("failed to sign JWT: %v", err)
	}

	router, err := newRouter(cfg)
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/bookings",
		strings.NewReader(`{"slot_id":42}`),
	)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+tokenJWT)
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusBadGateway {
		t.Errorf("expected: %d, received: %d", http.StatusBadGateway, recorder.Code)
	}

	if countPostReq.Load() != 1 {
		t.Errorf("ERDTREE received %d POST requests, want 1", countPostReq.Load())
	}

}
