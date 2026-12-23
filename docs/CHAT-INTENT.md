# Chat Intent Embeddings (A-04)

> Source of truth for the optional intent embedding path. Tracked document.
> Spanish mirror: `CHAT-INTENT-ES.md`.

## Decision

`chat/internal/bot` keeps the existing keyword classifier (`classify`) as fallback and adds an optional embedding-first path:

1. `Engine.ProcessContext()` resolves exact UI commands (`main_menu`, `hello`, `cancel`, etc.) via keyword without an API call.
2. Explicit human-support requests (`contact_admin` keyword result) are resolved deterministically before embeddings, so model ranking never replaces the admin handoff.
3. For the rest, when `CHAT_INTENT_EMBED_ENABLED=true` and configuration is complete, it redacts PII with `rag.Redact` and calls `POST {CHAT_INTENT_EMBED_BASE_URL}/embeddings` **once** with the redacted text.
4. It computes cosine similarity against per-intent prototypes (`en`, `es`, `any`) and takes the maximum.
5. If `score >= CHAT_INTENT_EMBED_THRESHOLD`, it uses that intent. Otherwise, or on call failure, cap exceeded, or kill switch, it runs the keyword `classify()` on the original message.

## Chosen route: API (B)

In-process ONNX Runtime + MiniLM was rejected because the repo has no inference runtime, the Go binding requires cgo and a native library per OS, and the model weighs ~100 MB; that complicates CI (`ubuntu-latest`) and local Windows builds. The API route reuses the existing OpenAI-compatible pattern, with a monthly cap, Mongo ledger, timeout and degradation.

## Model and prototypes

- Code fallback defaults: `text-embedding-3-small` (OpenAI-compatible, ~$0.02/1M tokens). The calibrated live configuration uses Gemini `gemini-embedding-001` with `CHAT_INTENT_EMBED_DIMENSIONS=768`; re-calibrate the threshold when changing provider or model.
- Anchors: `chat/internal/bot/intent_embed_assets/anchors.json`, 9 actionable intents x 2 languages x 4 synthetic phrases = 72.
- At startup it makes one batch call with the 72 anchors, averages vectors per `(lang, intent)` and L2-normalizes them. `any` is the mean of `en` and `es`.
- No model-specific vectors are versioned; they are derived at runtime with the configured model, avoiding dimension/model mismatch.
- No training from scratch, GPU or fine-tuning.
- The tiny logistic head is skipped: there is no real labeled dataset yet and cosine + threshold is sufficient and calibratable. If a real dataset appears later, the head can use the 9 similarities as features.

## Intents

The repo defines 10 real classifier intents: 9 actionable + `fallback`. Issue A-04 mentions "11 intents"; `IntentRAGAnswer` exists in `assistant.go` as a RAG reply marker and is not produced by `classify()`. No 11th classifier intent was invented. The suite covers all 10 real intents (10 cases each, 5 per language). If an 11th classifier intent is specified, add its classifier constant, anchors, fixture cases and eval together.

## Environment variables

| VAR | Default | Behavior |
|---|---|---|
| `CHAT_INTENT_EMBED_ENABLED` | `false` | Rollback to keyword-only. |
| `CHAT_INTENT_KILL_SWITCH` | `false` | Stops the embedding path. |
| `CHAT_INTENT_EMBED_API_KEY` | `""` | Bearer token; empty disables. |
| `CHAT_INTENT_EMBED_BASE_URL` | `https://api.openai.com/v1` | OpenAI-compatible base URL. |
| `CHAT_INTENT_EMBED_MODEL` | `text-embedding-3-small` | Embedding model. |
| `CHAT_INTENT_EMBED_DIMENSIONS` | `0` | `0` omits the parameter; set `768` for the calibrated Gemini setup. |
| `CHAT_INTENT_EMBED_TIMEOUT_MS` | `800` | HTTP timeout. |
| `CHAT_INTENT_EMBED_MONTHLY_CAP_USD` | `0` | Monthly cap; `<=0` disables. |
| `CHAT_INTENT_EMBED_PRICE_PER_MTOK` | `0` | USD per 1M tokens; `<=0` disables. |
| `CHAT_INTENT_EMBED_THRESHOLD` | `0.695` | Minimum cosine; below falls back to keyword. |

`IntentEmbedEnabled()` is fail-closed: flag + key + model + base URL + cap > 0 + price > 0, and kill switch off.

## Cost and cap

- Token estimate: `len(text)/3 + 2` (deliberately conservative).
- Atomic reservation in Mongo `intent_embed_usage` via `llm.NewMongoStore`; reconciled with `usage.prompt_tokens` or `usage.total_tokens`.
- Exceeding the cap returns `ErrEmbedCapExceeded` -> keyword fallback + `chat_intent_embed_cap_exceeded_total`.
- The guard is a best-effort application-side budget cap, not a provider-side hard limit. A request accepted by the provider whose response is lost or times out may still be billed after the reservation is released. Keep a provider-side budget/hard limit as the outer ceiling and set this cap below it. An underestimated `PRICE_PER_MTOK` or a failed ledger adjustment can also let actual spend drift above the local ledger. Ledger adjustment failures are logged without content.
- Expected cost: ~0.0000001-0.000001 USD/message; example cap `0.50 USD/month`.

## Threshold and calibration

- Default `0.695`, aligned in `DefaultIntentEmbedThreshold`, `config.go` and this document.
- Calibrated with Gemini `gemini-embedding-001` (`dimensions=768`) on the 100-case synthetic fixture: accuracy `0.960` (96/100), worst intent payment `0.800`, p99 `428 ms`, 0 embed errors.
- Re-calibrate with the real provider before changing model, dimensions or provider:
  - `CHAT_INTENT_EMBED_LIVE=1 go test ./internal/bot -run TestParaphraseAccuracyLive -v`
  - `go run ./cmd/botcheck --paraphrases --json`
- Criteria: global accuracy >= 85%, worst intent >= 70%, p99 < 800 ms, 0 errors.
- If es/en need different thresholds, evolve to a per-language map without changing the contract.

## Metrics and logs

Prometheus metrics:

- `chat_intent_embed_requests_total{outcome}` (`ok|below_threshold|error|cap_exceeded|kill_switch|disabled`)
- `chat_intent_fallback_total{reason}`
- `chat_intent_confidence` (histogram; exposes `_bucket`)
- `chat_intent_embed_latency_ms`
- `chat_intent_embed_tokens_total`
- `chat_intent_embed_cap_exceeded_total`
- `chat_intent_embed_enabled` (0/1)

Redacted logs: only `reason`, `lang`, `latency_ms` and `confidence` on fallback. **Never** log `content`, tokenized URIs or provider bodies. HTTP errors expose only status; transport errors expose only `timeout`, `canceled` or `transport error` (never the endpoint URL).

## Dataset and PII

- `chat/testdata/intent-paraphrases.json`: 100 synthetic paraphrases, 50 es / 50 en, 10 real intents, 10 cases per intent (5 per language), `split: test`.
- No PHI/PII: no names, emails, phones, real dates, diagnoses or patient data.
- No real user content or the ~2500-appointment seed is used as training data.
- `ml/registry` has no labeled chat-intent dataset; it is not used.
- User text sent to the embedding provider is redacted first via `rag.Redact` (email, CURP, RFC, NSS, appointment ID, card, phone, DOB placeholders); the original text stays local for keyword fallback. Free-text names and street addresses are not reliably regex-able, so do not send them to the provider outside the redaction ceiling.
- Public datasets are reference for patterns only, never a training substitute:
  - MASSIVE — https://github.com/alexa/massive — ~1M utterances, 51 languages; reported license CC BY 4.0 (verify before use).
  - CLINC150 — https://github.com/clinc/oos-eval — ~23.7k utterances, English; license CC BY 3.0 (repository `LICENSE` is CC BY 3.0 Unported).
  - MTOP — https://fb.me/mtop_dataset (redirects to https://dl.fbaipublicfiles.com/mtop/mtop.zip), paper https://arxiv.org/abs/2008.09335 — ~100k utterances, 6 languages; the former `github.com/facebookresearch/mtop` URL is gone, and Hugging Face mirrors list CC BY-SA 4.0 (verify before use).

## Rollback and kill switch

- Rollback: `CHAT_INTENT_EMBED_ENABLED=false` (default) and restart. Without the flag, `NewEngine` injects no classifier and behavior is identical to the current keyword path.
- Kill switch: `CHAT_INTENT_KILL_SWITCH=true` and restart; it cuts calls and uses keyword. The flag is read at startup.
- Cap: when `CHAT_INTENT_EMBED_MONTHLY_CAP_USD` is exceeded, each message falls back to keyword and the cap metric increments.

## `lang` contract

`useChat.js` and `?lang=` do not change. The hub still takes `lang` from the query and `Engine.Lang()` still returns `en|es`. The classifier uses `lang` as a hint; if unknown, it uses `any` prototypes.
