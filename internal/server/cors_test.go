package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/han/go-ecommerce/internal/server"
)

func TestCORSPreflightAndAuthorization(t *testing.T) {
	const origin = "https://app.example.com"
	const profile = "/auth/getProfile"
	t.Setenv("CORS_ALLOWED_ORIGINS", " http://localhost:5173, "+origin+", *, null ")
	f := setup(t)
	router := server.NewRouter(f.db, f.jwt)

	preflight := httptest.NewRequest(http.MethodOptions, profile, nil)
	preflight.Header.Set("Origin", origin)
	preflight.Header.Set("Access-Control-Request-Method", http.MethodGet)
	preflight.Header.Set("Access-Control-Request-Headers", "authorization,content-type")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, preflight)
	if response.Code != http.StatusNoContent ||
		response.Header().Get("Access-Control-Allow-Origin") != origin ||
		!strings.Contains(response.Header().Get("Access-Control-Allow-Methods"), http.MethodGet) ||
		response.Header().Get("Access-Control-Allow-Headers") != "Authorization, Content-Type" {
		t.Fatalf("preflight status=%d headers=%v", response.Code, response.Header())
	}

	accessToken, err := f.jwt.GenerateAccessToken(f.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	authorized := httptest.NewRequest(http.MethodGet, profile, nil)
	authorized.Header.Set("Origin", origin)
	authorized.Header.Set("Authorization", "Bearer "+accessToken)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized)
	if response.Code != http.StatusOK || response.Header().Get("Access-Control-Allow-Origin") != origin {
		t.Fatalf("authorized request status=%d headers=%v", response.Code, response.Header())
	}

	for _, tt := range []struct {
		origin string
		allow  string
	}{
		{origin, origin},
		{"http://localhost:5173", "http://localhost:5173"},
		{"https://app.example.com.evil.example", ""},
		{"null", ""},
		{"", ""},
	} {
		request := httptest.NewRequest(http.MethodGet, profile, nil)
		request.Header.Set("Origin", tt.origin)
		response = httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != http.StatusUnauthorized ||
			response.Header().Get("Access-Control-Allow-Origin") != tt.allow ||
			response.Header().Get("Vary") != "Origin" {
			t.Errorf("origin %q: status=%d headers=%v", tt.origin, response.Code, response.Header())
		}
	}
}

func TestCORSDisabledWithoutOrigins(t *testing.T) {
	t.Setenv("CORS_ALLOWED_ORIGINS", "")
	f := setup(t)
	request := httptest.NewRequest(http.MethodGet, "/health", nil)
	request.Header.Set("Origin", "https://app.example.com")
	response := httptest.NewRecorder()
	server.NewRouter(f.db, f.jwt).ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("status=%d headers=%v", response.Code, response.Header())
	}
}
