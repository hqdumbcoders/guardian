package main

import (
	"fmt"
	"hqdumbcoders/guardian/internal/auth"
	"hqdumbcoders/guardian/internal/config"
	"hqdumbcoders/guardian/internal/proxy"
	"hqdumbcoders/guardian/internal/requestid"
	"log"
	"net/http"
	"net/url"
)

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

const (
	appName    = "guardian"
	appVersion = "0.1.0"
)

func healthHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	} else {
		w.Header().Set("Allow", "GET")
		w.WriteHeader(http.StatusMethodNotAllowed)
		w.Write([]byte("405 Not Allowed"))
	}
}

func parseUpstreamURL(rawURL string) (*url.URL, error) {
	target, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parse upstream URL: %w", err)
	}

	if target.Scheme != "http" && target.Scheme != "https" {
		return nil, fmt.Errorf("expected: %s, received: %s", "http or https", target.Scheme)
	}

	if target.Host == "" {
		return nil, fmt.Errorf("upstream URL: empty host")
	}

	return target, nil
}

func newRouter(cfg config.Config) (*http.ServeMux, error) {
	gladosURL, err := parseUpstreamURL(cfg.GladosURL)
	if err != nil {
		return nil, fmt.Errorf("glados URL: %w", err)
	}

	erdtreeURL, err := parseUpstreamURL(cfg.ErdtreeURL)
	if err != nil {
		return nil, fmt.Errorf("erdtree URL: %w", err)
	}

	gladosProxy := proxy.New(gladosURL, "glados")
	erdtreeProxy := proxy.New(erdtreeURL, "erdtree")

	mux := http.NewServeMux()

	handleProxy := func(pattern string, handler http.Handler) {
		mux.Handle(pattern, auth.StripIdentityHeaders(handler))
	}
	handleProtectedProxy := func(pattern string, handler http.Handler) {
		handleProxy(pattern, auth.Middleware(handler, cfg.AccessTokenSecret))
	}

	handleProxy("POST /api/v1/users", gladosProxy)
	handleProxy("POST /api/v1/auth/login", gladosProxy)
	handleProtectedProxy("POST /api/v1/auth/logout", gladosProxy)
	handleProxy("POST /api/v1/auth/refresh", gladosProxy)
	handleProtectedProxy("GET /api/v1/users/{user_id}", gladosProxy)
	handleProtectedProxy("PATCH /api/v1/users/{user_id}", gladosProxy)
	handleProtectedProxy("DELETE /api/v1/users/{user_id}", gladosProxy)

	handleProtectedProxy("POST /api/v1/products", auth.RequireRole(erdtreeProxy, "master"))
	handleProtectedProxy("GET /api/v1/products", erdtreeProxy)
	handleProtectedProxy("GET /api/v1/products/{id}", erdtreeProxy)
	handleProtectedProxy("PUT /api/v1/products/{id}", auth.RequireRole(erdtreeProxy, "master"))
	handleProtectedProxy("PATCH /api/v1/products/{id}", auth.RequireRole(erdtreeProxy, "master"))
	handleProtectedProxy("DELETE /api/v1/products/{id}", auth.RequireRole(erdtreeProxy, "master"))

	handleProtectedProxy("POST /api/v1/slots", auth.RequireRole(erdtreeProxy, "master"))
	handleProtectedProxy("GET /api/v1/slots", erdtreeProxy)
	handleProtectedProxy("GET /api/v1/slots/{slot_id}", erdtreeProxy)
	handleProtectedProxy("PATCH /api/v1/slots/{slot_id}", auth.RequireRole(erdtreeProxy, "master"))
	handleProtectedProxy("DELETE /api/v1/slots/{slot_id}", auth.RequireRole(erdtreeProxy, "master"))

	handleProtectedProxy("POST /api/v1/bookings", auth.RequireRole(erdtreeProxy, "client"))
	handleProtectedProxy("GET /api/v1/bookings/{id}", auth.RequireRole(erdtreeProxy, "client"))
	handleProtectedProxy("DELETE /api/v1/bookings/{id}", erdtreeProxy)

	mux.HandleFunc("/health", healthHandler)
	return mux, nil
}

func logLocalRoutingErrors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := &statusWriter{
			ResponseWriter: w,
			status:         http.StatusOK,
		}
		next.ServeHTTP(response, r)

		if r.Pattern != "" {
			return
		}

		switch response.status {
		case http.StatusNotFound, http.StatusMethodNotAllowed:
			id, _ := requestid.FromContext(r.Context())
			log.Printf("status=%d, method=%s, path=%s, correlation_id=%s",
				response.status, r.Method, r.URL.EscapedPath(), id)
		}
	})
}

func newServer(cfg config.Config) (*http.Server, error) {
	handler, err := newRouter(cfg)
	if err != nil {
		return nil, fmt.Errorf("create router: %w", err)
	}

	return &http.Server{
		Addr:    ":8000",
		Handler: requestid.Middleware(logLocalRoutingErrors(handler)),
	}, nil
}

func main() {
	fmt.Printf("starting: %s %s\n", appName, appVersion)

	cfg, err := config.LoadConfig()
	if err != nil {
		log.Fatal(err)
	}

	server, err := newServer(cfg)
	if err != nil {
		log.Fatal(err)
	}

	if err := server.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}
