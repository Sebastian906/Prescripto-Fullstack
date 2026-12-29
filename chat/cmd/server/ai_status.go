package main

import (
	"context"
	"net/http"
	"time"

	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/auth"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/config"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/llm"
	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/repository"
	"github.com/labstack/echo/v4"
)

type aiRuntime struct {
	RAGEnabled    bool
	RAGChunks     int
	RAGTopK       int
	IntentEnabled bool
}

type aiStatusResponse struct {
	Success     bool `json:"success"`
	RAG         struct {
		Enabled bool `json:"enabled"`
		Chunks  int  `json:"chunks"`
		TopK    int  `json:"topK"`
	} `json:"rag"`
	IntentEmbed struct {
		Enabled bool `json:"enabled"`
	} `json:"intentEmbed"`
	Triage struct {
		Enabled bool `json:"enabled"`
	} `json:"triage"`
	LLM struct {
		Month    string  `json:"month"`
		CapUSD   float64 `json:"capUsd"`
		SpentUSD float64 `json:"spentUsd"`
	} `json:"llm"`
}

func handleAIStatus(c echo.Context, repo *repository.Repo, v *auth.Validator, cfg *config.Config, rt aiRuntime) error {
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

	ctx, cancel := context.WithTimeout(c.Request().Context(), 5*time.Second)
	defer cancel()

	month := time.Now().UTC().Format("2006-01")
	spent, err := llm.NewMongoStore(repo.Collection("llm_usage")).Spent(ctx, month)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"message": "usage unavailable"})
	}

	var out aiStatusResponse
	out.Success = true
	out.RAG.Enabled = rt.RAGEnabled
	out.RAG.Chunks = rt.RAGChunks
	out.RAG.TopK = rt.RAGTopK
	out.IntentEmbed.Enabled = rt.IntentEnabled
	out.Triage.Enabled = cfg.TriageActive()
	out.LLM.Month = month
	out.LLM.CapUSD = cfg.LLMMonthlyCapUSD
	out.LLM.SpentUSD = spent
	return c.JSON(http.StatusOK, out)
}
