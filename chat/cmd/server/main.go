package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/auth"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/config"
	chatMiddleware "github.com/Sebastian906/Prescripto-Fullstack/chat/internal/middleware"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/repository"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/socket"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/triage"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	_ "github.com/Sebastian906/Prescripto-Fullstack/chat/docs"
)

func main() {
	cfg := config.Load()
	// Fail-closed triage gate: CHAT_TRIAGE_ENABLED + ML_FEATURE_STORE_ENABLED
	// + valid CHAT_TRIAGE_DEADLINE. Default leaves the hook a no-op.
	triage.SetGate(cfg.TriageActive)

	repo, err := repository.New(cfg.MongoURI, cfg.MongoDB)
	if err != nil {
		log.Fatalf("mongo connect: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = repo.Disconnect(ctx)
	}()

	jwtValidator := auth.NewValidator(cfg.JWTSecret)
	if cfg.JWTSecretPrevious != "" {
		// Dual-accept window: previous accepted only with a valid deadline (fail closed otherwise).
		if deadline, err := time.Parse(time.RFC3339, cfg.JWTRotationDeadline); err == nil {
			jwtValidator = auth.NewValidatorWithRotation(cfg.JWTSecret, cfg.JWTSecretPrevious, deadline)
		} else {
			log.Printf("config: invalid JWT_ROTATION_DEADLINE %q, previous secret rejected", cfg.JWTRotationDeadline)
		}
	}
	hub := socket.NewHub(repo)
	ai := wireRAG(cfg, repo, hub)
	ai.IntentEnabled = wireIntentEmbed(cfg, repo, hub)
	// H-04a wiring: gauge reads effective depth; counter counts drops.
	if m, err := socket.RegisterInboundMetrics(func() float64 { return float64(hub.PendingLen()) }, prometheus.DefaultRegisterer); err != nil {
		log.Printf("metrics: register: %v", err)
	} else {
		hub.AttachMetrics(m)
	}
	hubCtx, hubCancel := context.WithCancel(context.Background())
	defer hubCancel()
	hubDone := make(chan struct{})
	go func() {
		defer close(hubDone)
		if err := hub.RunContext(hubCtx); err != nil {
			log.Printf("hub stopped: %v", err)
		}
	}()
	// The WS upgrader allowlist lives in socket (CheckOrigin). Without this
	// call it would fall back to the local-frontend defaults.
	socket.SetAllowedOrigins(cfg.AllowedOrigins)

	e := echo.New()
	e.HideBanner = true
	// Request id + redacted JSON access log: method/status/latency/requestId
	// only. Never URI, body, tokens or auth headers.
	e.Use(middleware.RequestID())
	e.Use(middleware.RequestLoggerWithConfig(chatMiddleware.AccessLogConfig()))

	// Observability: http_requests_total + http_request_duration_seconds.
	// Registered before Recover so recovered panics are observed as 500.
	if hm, err := chatMiddleware.RegisterHTTPMetrics(prometheus.DefaultRegisterer); err != nil {
		log.Printf("metrics: http register: %v", err)
	} else {
		e.Use(hm.Middleware())
	}

	e.Use(middleware.Recover())
	e.Use(middleware.CORSWithConfig(middleware.CORSConfig{
		AllowOrigins: cfg.AllowedOrigins,
		AllowMethods: []string{http.MethodGet, http.MethodPost, http.MethodPatch, http.MethodOptions},
		// `dtoken` stays allowed but unused: human handoff is admin-only and
		// no chat handler reads `dtoken` (doctors never chat).
		AllowHeaders: []string{echo.HeaderAuthorization, echo.HeaderContentType, "token", "atoken", "dtoken"},
	}))

	// Rate limiting: WS handshake 10/min/IP, /pending 60/min/admin
	wsRateLimit := chatMiddleware.RateLimitMiddleware(10.0/60.0, 2) // 10 req/min = 0.167/sec, burst 2
	// /pending is keyed by validated admin ID (IP fallback when unauthenticated),
	// preserving 60 req/min with burst 10 per admin.
	pendingByAdmin := chatMiddleware.RateLimitByKeyMiddleware(60.0/60.0, 10, func(c echo.Context) string {
		atoken := c.Request().Header.Get("atoken")
		if atoken == "" {
			atoken = c.Request().Header.Get(echo.HeaderAuthorization)
		}
		if atoken == "" {
			atoken = c.QueryParam("atoken")
		}
		if claims, err := jwtValidator.ValidateAdmin(atoken); err == nil && claims.UserID != "" {
			return "admin:" + claims.UserID
		}
		ip := c.RealIP()
		if ip == "" {
			ip = c.Request().RemoteAddr
		}
		return "ip:" + ip
	})

	e.GET("/health", func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
	})

	// H-04a: default registry; chat_hub_inbound_len visible here.
	e.GET("/metrics", echo.WrapHandler(promhttp.Handler()))

	e.Static("/swagger", "docs")
	e.File("/swagger/doc.json", "docs/swagger.json")

	e.GET("/ws/chat", func(c echo.Context) error {
		return hub.HandleUserWS(c, jwtValidator)
	}, wsRateLimit)

	e.GET("/ws/admin/:conversationId", func(c echo.Context) error {
		return hub.HandleAdminWS(c, jwtValidator)
	}, wsRateLimit)

	e.GET("/api/chat/pending", func(c echo.Context) error {
		return handlePending(c, repo, jwtValidator)
	}, pendingByAdmin)

	e.GET("/api/chat/ai-status", func(c echo.Context) error {
		return handleAIStatus(c, repo, jwtValidator, cfg, ai)
	}, pendingByAdmin)

	e.GET("/api/chat/history/:conversationId", func(c echo.Context) error {
		return handleHistory(c, repo, jwtValidator)
	})

	e.PATCH("/api/chat/close/:conversationId", func(c echo.Context) error {
		return handleClose(c, repo, jwtValidator)
	})

	go func() {
		if err := e.Start(":" + cfg.Port); err != nil && err != http.ErrServerClosed {
			log.Fatalf("echo start: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	// Drain path: stop dispatch first, RunContext drains central+workers.
	hubCancel()
	// Wait for the drain before returning so the deferred repo.Disconnect
	// cannot close Mongo underneath in-flight handlers.
	select {
	case <-hubDone:
	case <-time.After(10 * time.Second):
		log.Printf("hub drain timeout")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := e.Shutdown(ctx); err != nil {
		log.Printf("echo shutdown: %v", err)
	}
	log.Println("chat-service stopped")
}

func handlePending(c echo.Context, repo *repository.Repo, v *auth.Validator) error {
	atoken := c.Request().Header.Get("atoken")
	if atoken == "" {
		// try Authorization header as alternative (Bearer ...)
		atoken = c.Request().Header.Get(echo.HeaderAuthorization)
	}
	if atoken == "" {
		atoken = c.QueryParam("atoken")
	}

	if _, err := v.ValidateAdmin(atoken); err != nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"message": "unauthorized"})
	}

	ctx, cancel := context.WithTimeout(c.Request().Context(), 5*time.Second)
	defer cancel()

	convs, err := repo.FindByStatus(ctx, repository.StatusWaitingAdmin)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"message": err.Error()})
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "conversations": convs})
}

func handleHistory(c echo.Context, repo *repository.Repo, v *auth.Validator) error {
	token := c.Request().Header.Get("token")
	if token == "" {
		token = c.QueryParam("token")
	}
	claims, err := v.Validate(token)
	if err != nil {
		atoken := c.Request().Header.Get("atoken")
		if atoken == "" {
			// try Authorization header as alternative
			atoken = c.Request().Header.Get(echo.HeaderAuthorization)
		}
		if atoken == "" {
			atoken = c.QueryParam("atoken")
		}
		if _, err2 := v.ValidateAdmin(atoken); err2 != nil {
			return c.JSON(http.StatusUnauthorized, map[string]string{"message": "unauthorized"})
		}
		claims = nil
	}

	convID := c.Param("conversationId")
	limitRaw := c.QueryParam("limit")
	beforeRaw := c.QueryParam("before")

	// Back-compat: sin query params → conversación completa (contrato legacy).
	if limitRaw == "" && beforeRaw == "" {
		ctx, cancel := context.WithTimeout(c.Request().Context(), 5*time.Second)
		defer cancel()

		conv, err := repo.FindByID(ctx, convID)
		if err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "not found"})
		}

		if claims != nil && conv.UserID != claims.UserID {
			return c.JSON(http.StatusForbidden, map[string]string{"message": "forbidden"})
		}

		return c.JSON(http.StatusOK, map[string]any{"success": true, "conversation": conv})
	}

	// Rama paginada: validar params a nivel handler (sin pipe global).
	limit, err := repository.ParseHistoryLimit(limitRaw)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"message": "invalid limit: must be 1-100"})
	}
	before, hasBefore, err := repository.ParseHistoryBefore(beforeRaw)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"message": "invalid before: use ISO-8601 or epoch ms"})
	}

	ctx, cancel := context.WithTimeout(c.Request().Context(), 5*time.Second)
	defer cancel()

	page, meta, err := repo.GetHistoryPage(ctx, convID, before, hasBefore, limit)
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"message": "not found"})
	}

	if claims != nil && meta.UserID != claims.UserID {
		return c.JSON(http.StatusForbidden, map[string]string{"message": "forbidden"})
	}

	effectiveBefore := beforeRaw
	if !hasBefore {
		effectiveBefore = ""
	}
	return c.JSON(http.StatusOK, map[string]any{
		"success":        true,
		"conversationId": convID,
		"userID":         meta.UserID,
		"status":         meta.Status,
		"messages":       page.Messages,
		"pagination": map[string]any{
			"limit":      limit,
			"before":     effectiveBefore,
			"nextBefore": page.NextBefore,
			"hasMore":    page.HasMore,
			"total":      page.Total,
		},
	})
}

func handleClose(c echo.Context, repo *repository.Repo, v *auth.Validator) error {
	atoken := c.Request().Header.Get("atoken")
	if atoken == "" {
		atoken = c.Request().Header.Get(echo.HeaderAuthorization)
	}
	if atoken == "" {
		atoken = c.QueryParam("atoken")
	}
	if _, err := v.ValidateAdmin(atoken); err != nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"message": "unauthorized"})
	}

	convID := c.Param("conversationId")
	ctx, cancel := context.WithTimeout(c.Request().Context(), 5*time.Second)
	defer cancel()

	if err := repo.UpdateStatus(ctx, convID, repository.StatusClosed); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"message": err.Error()})
	}
	return c.JSON(http.StatusOK, map[string]string{"success": "true", "message": "Conversation closed"})
}
