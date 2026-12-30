package middleware

import (
	"encoding/json"
	"log"
	"os"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
)

// accessLogger has no date/time prefix so every line is a complete JSON
// document (std log adds LstdFlags by default).
var accessLogger = log.New(os.Stdout, "", 0)

// redactedLogLine is the only shape emitted for HTTP requests:
// method, status, latency and requestId. Never URI, body, tokens or headers.
type redactedLogLine struct {
	Method    string `json:"method"`
	Status    int    `json:"status"`
	LatencyMs int64  `json:"latencyMs"`
	RequestID string `json:"requestId"`
}

// AccessLogConfig wraps Echo's RequestLogger with a redacted JSON line.
// LogURI / LogHeader / LogValues stay off on purpose: query strings carry
// token/atoken.
func AccessLogConfig() middleware.RequestLoggerConfig {
	return middleware.RequestLoggerConfig{
		LogMethod:  true,
		LogStatus:  true,
		LogLatency: true,
		LogValuesFunc: func(c echo.Context, v middleware.RequestLoggerValues) error {
			line, err := json.Marshal(redactedLogLine{
				Method:    v.Method,
				Status:    v.Status,
				LatencyMs: v.Latency.Milliseconds(),
				RequestID: c.Response().Header().Get(echo.HeaderXRequestID),
			})
			if err != nil {
				return err
			}
			// std log, not c.Logger(): echo.New() sets the echo logger level to
			// ERROR, which silently drops Infof lines.
			accessLogger.Print(string(line))
			return nil
		},
	}
}
