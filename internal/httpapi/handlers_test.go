package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/soulteary/gorge-mailer/internal/config"
	"github.com/soulteary/gorge-mailer/internal/mailer"

	"github.com/labstack/echo/v4"
)

func newTestDeps(t *testing.T, token string) *Deps {
	t.Helper()
	d, err := mailer.NewDispatcher([]config.MailerSpec{
		{Key: "test-mailer", Type: "test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &Deps{Dispatcher: d, Token: token, BodyLimit: 524288}
}

func TestHealthz(t *testing.T) {
	e := echo.New()
	deps := newTestDeps(t, "")
	RegisterRoutes(e, deps)

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
}

func TestSend_Success(t *testing.T) {
	e := echo.New()
	deps := newTestDeps(t, "")
	RegisterRoutes(e, deps)

	body := `{
		"message": {
			"from": {"address": "sender@example.com"},
			"to": [{"address": "rcpt@example.com"}],
			"subject": "Test",
			"textBody": "Hello"
		}
	}`

	req := httptest.NewRequest(http.MethodPost, "/api/mailer/send", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"mailerKey":"test-mailer"`) {
		t.Fatalf("unexpected response: %s", rec.Body.String())
	}
}

func TestSend_MissingFrom(t *testing.T) {
	e := echo.New()
	deps := newTestDeps(t, "")
	RegisterRoutes(e, deps)

	body := `{"message": {"to": [{"address": "rcpt@example.com"}], "subject": "Test"}}`
	req := httptest.NewRequest(http.MethodPost, "/api/mailer/send", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "from address is required") {
		t.Fatalf("unexpected error: %s", rec.Body.String())
	}
}

func TestSend_MissingTo(t *testing.T) {
	e := echo.New()
	deps := newTestDeps(t, "")
	RegisterRoutes(e, deps)

	body := `{"message": {"from": {"address": "a@b.com"}, "subject": "Test"}}`
	req := httptest.NewRequest(http.MethodPost, "/api/mailer/send", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestSend_MissingSubject(t *testing.T) {
	e := echo.New()
	deps := newTestDeps(t, "")
	RegisterRoutes(e, deps)

	body := `{"message": {"from": {"address": "a@b.com"}, "to": [{"address": "c@d.com"}]}}`
	req := httptest.NewRequest(http.MethodPost, "/api/mailer/send", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestTokenAuth_Reject(t *testing.T) {
	e := echo.New()
	deps := newTestDeps(t, "secret-token")
	RegisterRoutes(e, deps)

	req := httptest.NewRequest(http.MethodGet, "/api/mailer/mailers", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestTokenAuth_Header(t *testing.T) {
	e := echo.New()
	deps := newTestDeps(t, "secret-token")
	RegisterRoutes(e, deps)

	req := httptest.NewRequest(http.MethodGet, "/api/mailer/mailers", nil)
	req.Header.Set("X-Service-Token", "secret-token")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestTokenAuth_QueryParam(t *testing.T) {
	e := echo.New()
	deps := newTestDeps(t, "secret-token")
	RegisterRoutes(e, deps)

	req := httptest.NewRequest(http.MethodGet, "/api/mailer/mailers?token=secret-token", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestListMailers(t *testing.T) {
	e := echo.New()
	deps := newTestDeps(t, "")
	RegisterRoutes(e, deps)

	req := httptest.NewRequest(http.MethodGet, "/api/mailer/mailers", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"test-mailer"`) {
		t.Fatalf("expected test-mailer in response: %s", rec.Body.String())
	}
}

func TestTruncateUTF8(t *testing.T) {
	s := "Hello, \xe4\xb8\x96\xe7\x95\x8c" // "Hello, 世界" = 7 + 3 + 3 = 13 bytes

	// 10 bytes exactly includes "Hello, " (7) + "世" (3)
	truncated := truncateUTF8(s, 10)
	if truncated != "Hello, \xe4\xb8\x96" {
		t.Fatalf("limit=10: expected 'Hello, 世', got %q (len=%d)", truncated, len(truncated))
	}

	// 9 bytes falls in the middle of "世" (3-byte rune), should back up to 7
	truncated = truncateUTF8(s, 9)
	if truncated != "Hello, " {
		t.Fatalf("limit=9: expected 'Hello, ', got %q (len=%d)", truncated, len(truncated))
	}

	// 8 bytes also falls in the middle of "世"
	truncated = truncateUTF8(s, 8)
	if truncated != "Hello, " {
		t.Fatalf("limit=8: expected 'Hello, ', got %q (len=%d)", truncated, len(truncated))
	}

	short := "Hi"
	if truncateUTF8(short, 100) != "Hi" {
		t.Fatal("should not truncate short strings")
	}
}
