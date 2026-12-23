package auth

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLocalSessionToken(t *testing.T) {
	_, h, path, _ := newTestAuthHandler(t, true)
	get := func(token string) int {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4180/api/v1/protected", nil)
		req.RemoteAddr = "127.0.0.1:40000"
		if token != "" {
			req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: token})
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	token, err := LocalSessionToken(path, time.Now())
	if err != nil || token == "" {
		t.Fatal(err)
	}
	if get("") != http.StatusUnauthorized || get(token) != http.StatusOK {
		t.Fatal("loopback must need the token and accept it")
	}
	old, err := LocalSessionToken(path, time.Now().Add(-2*LocalTokenTTL))
	if err != nil || get(old) != http.StatusUnauthorized {
		t.Fatal("the token must expire")
	}
	if _, err := LocalSessionToken(filepath.Join(t.TempDir(), "auth.json"), time.Now()); err == nil {
		t.Fatal("no token without auth.json")
	}
	off := filepath.Join(t.TempDir(), "auth.json")
	if err := os.WriteFile(off, []byte(`{"enabled":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if token, err := LocalSessionToken(off, time.Now()); err != nil || token != "" {
		t.Fatalf("token=%q err=%v", token, err)
	}
}
