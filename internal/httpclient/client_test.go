package httpclient

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestValidateServerURL(t *testing.T) {
	valid := []string{
		"https://app.emmlin.com",
		"https://app.emmlin.com/",
		"http://localhost:8080",
		"http://127.0.0.1:8080",
		"http://[::1]:8080",
	}
	for _, raw := range valid {
		if _, err := ValidateServerURL(raw); err != nil {
			t.Errorf("expected %q to be valid, got error: %v", raw, err)
		}
	}

	invalid := []string{
		"",
		"http://app.emmlin.com",
		"http://10.0.0.5:8080",
		"ftp://app.emmlin.com",
		"https://user:pass@app.emmlin.com",
	}
	for _, raw := range invalid {
		if _, err := ValidateServerURL(raw); err == nil {
			t.Errorf("expected %q to be rejected, but got nil error", raw)
		}
	}
}

func TestClientRefusesRedirectsToProtectBearerToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example/steal", http.StatusFound)
	}))
	defer srv.Close()

	c := New(5 * time.Second)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/sync", nil)
	req.Header.Set("Authorization", "Bearer scy_live_secret")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("expected 302 returned directly without following redirect, got %d", resp.StatusCode)
	}
}
