package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	echomw "github.com/labstack/echo/v4/middleware"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func scrape(t *testing.T, reg *prometheus.Registry) string {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(rec, req)
	return rec.Body.String()
}

func TestHTTPMetrics_RecordsByRouteTemplate(t *testing.T) {
	reg := prometheus.NewRegistry()
	m, err := RegisterHTTPMetrics(reg)
	if err != nil {
		t.Fatalf("register metrics: %v", err)
	}
	e := echo.New()
	e.Use(m.Middleware())
	e.GET("/api/chat/history/:conversationId", func(c echo.Context) error {
		return c.String(http.StatusOK, "ok")
	})

	req := httptest.NewRequest(
		http.MethodGet,
		"/api/chat/history/507f1f77bcf86cd799439011?token=query-secret",
		nil,
	)
	req.Header.Set("token", "header-secret")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	body := scrape(t, reg)
	wantCount := `http_requests_total{method="GET",route="/api/chat/history/:conversationId",status="200"} 1`
	if !strings.Contains(body, wantCount) {
		t.Fatalf("missing %q in:\n%s", wantCount, body)
	}
	wantDur := `http_request_duration_seconds_count{method="GET",route="/api/chat/history/:conversationId",status="200"} 1`
	if !strings.Contains(body, wantDur) {
		t.Fatalf("missing %q in:\n%s", wantDur, body)
	}
	for _, leak := range []string{"query-secret", "header-secret", "507f1f77bcf86cd799439011"} {
		if strings.Contains(body, leak) {
			t.Fatalf("metrics leaked %q:\n%s", leak, body)
		}
	}
}

func TestHTTPMetrics_SkipsMetricsRoute(t *testing.T) {
	reg := prometheus.NewRegistry()
	m, err := RegisterHTTPMetrics(reg)
	if err != nil {
		t.Fatalf("register metrics: %v", err)
	}
	e := echo.New()
	e.Use(m.Middleware())
	e.GET("/metrics", func(c echo.Context) error {
		return c.String(http.StatusOK, "metrics")
	})
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))

	if body := scrape(t, reg); strings.Contains(body, `route="/metrics"`) {
		t.Fatalf("/metrics scrape must not be counted:\n%s", body)
	}
}

func TestHTTPMetrics_NormalizesUnknownMethod(t *testing.T) {
	reg := prometheus.NewRegistry()
	m, err := RegisterHTTPMetrics(reg)
	if err != nil {
		t.Fatalf("register metrics: %v", err)
	}
	e := echo.New()
	e.Use(m.Middleware())
	e.Add("PURGE", "/cache", func(c echo.Context) error {
		return c.String(http.StatusOK, "ok")
	})
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest("PURGE", "/cache", nil))

	body := scrape(t, reg)
	want := `http_requests_total{method="OTHER",route="/cache",status="200"} 1`
	if !strings.Contains(body, want) {
		t.Fatalf("missing %q in:\n%s", want, body)
	}
	if strings.Contains(body, `method="PURGE"`) {
		t.Fatalf("unknown method leaked into label:\n%s", body)
	}
}

func TestAccessLog_RedactedJSON(t *testing.T) {
	var out strings.Builder
	prev := accessLogger.Writer()
	accessLogger.SetOutput(&out)
	t.Cleanup(func() { accessLogger.SetOutput(prev) })
	e := echo.New()
	e.Use(echomw.RequestID())
	e.Use(echomw.RequestLoggerWithConfig(AccessLogConfig()))
	e.POST("/api/chat/history/:conversationId", func(c echo.Context) error {
		return c.String(http.StatusOK, "ok")
	})

	req := httptest.NewRequest(
		http.MethodPost,
		"/api/chat/history/abc?token=query-secret&atoken=admin-secret",
		strings.NewReader(`{"content":"private-content"}`),
	)
	req.Header.Set("token", "header-secret")
	req.Header.Set("Authorization", "Bearer bearer-secret")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	line := strings.TrimSpace(out.String())
	var parsed map[string]any
	if err := json.Unmarshal([]byte(line), &parsed); err != nil {
		t.Fatalf("access log line is not valid JSON: %q: %v", line, err)
	}
	if len(parsed) != 4 {
		t.Fatalf("unexpected fields in access log: %v", parsed)
	}
	if parsed["method"] != "POST" || parsed["status"] != float64(200) {
		t.Fatalf("unexpected method/status: %v", parsed)
	}
	if _, ok := parsed["latencyMs"].(float64); !ok {
		t.Fatalf("latencyMs is not numeric: %v", parsed["latencyMs"])
	}
	if id, ok := parsed["requestId"].(string); !ok || id == "" {
		t.Fatalf("requestId missing: %v", parsed["requestId"])
	}
	for _, leak := range []string{
		"query-secret",
		"admin-secret",
		"header-secret",
		"bearer-secret",
		"private-content",
		"/api/chat",
		"?token",
	} {
		if strings.Contains(line, leak) {
			t.Fatalf("log leaked %q: %q", leak, line)
		}
	}
}
