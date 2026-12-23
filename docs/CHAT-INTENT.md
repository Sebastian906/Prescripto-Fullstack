# Chat Intent Embeddings (A-04)

## Decisión

`chat/internal/bot` mantiene el clasificador keyword actual (`classify`) como fallback y añade una ruta opcional embedding-first:

1. `Engine.ProcessContext()` detecta comandos exactos de UI (`main_menu`, `hello`, `cancel`, etc.) y los resuelve por keyword sin llamada API.
2. Para el resto, si `CHAT_INTENT_EMBED_ENABLED=true` y la configuración está completa, llama **una vez** a `POST {CHAT_INTENT_EMBED_BASE_URL}/embeddings` con el texto del usuario.
3. Calcula coseno contra prototipos por intent (`en`, `es`, `any`) y toma el máximo.
4. Si `score >= CHAT_INTENT_EMBED_THRESHOLD`, usa ese intent.
5. Si está por debajo, falla la llamada, se alcanzó el cap o el kill-switch está activo, ejecuta exactamente `classify()` keyword.

## Ruta elegida: API (B)

Se descartó in-process con ONNX Runtime + MiniLM porque el repo no tiene runtime de inferencia, el binding Go requiere cgo y una librería nativa por SO, y el modelo pesa ~100 MB; eso complica CI (`ubuntu-latest`) y el build local Windows. La ruta API reutiliza el patrón OpenAI-compatible existente, con cap mensual, ledger Mongo, timeout y degradación.

## Modelo y prototipos

- Default: `text-embedding-3-small` (multilingüe es/en, 1536 dims, ~$0.02/1M tokens).
- Anclas: `chat/internal/bot/intent_embed_assets/anchors.json`, 9 intents accionables × 2 idiomas × 4 frases sintéticas = 72.
- Al arrancar se hace una llamada batch con las 72 anclas; se promedian vectores por `(lang, intent)` y se normalizan L2. Se genera `any` como media de `en`/`es`.
- No se versionan vectores específicos de modelo; se derivan en runtime con el mismo modelo configurado, evitando mismatch de dimensión/modelo.
- No hay training from scratch, GPU ni fine-tuning.
- Se omite el tiny logistic head: no hay dataset etiquetado real y coseno + umbral es suficiente y calibrable. Si en el futuro hay dataset, el head puede usar las 9 similitudes como features.

## Intents

El repo define 10 intents reales: 9 accionables + `fallback`. El issue menciona "11 intents"; `IntentRAGAnswer` existe en `assistant.go` como marca de respuesta RAG, no lo produce `classify()`. No se inventó un 11º intent. La suite cubre los 10 reales.

## Variables de entorno

| VAR | Default | Comportamiento |
|---|---|---|
| `CHAT_INTENT_EMBED_ENABLED` | `false` | Rollback a keyword-only. |
| `CHAT_INTENT_KILL_SWITCH` | `false` | Corta la ruta embeddings. |
| `CHAT_INTENT_EMBED_API_KEY` | `""` | Bearer token; vacío deshabilita. |
| `CHAT_INTENT_EMBED_BASE_URL` | `https://api.openai.com/v1` | Base OpenAI-compatible. |
| `CHAT_INTENT_EMBED_MODEL` | `text-embedding-3-small` | Modelo de embeddings. |
| `CHAT_INTENT_EMBED_TIMEOUT_MS` | `800` | Timeout HTTP. |
| `CHAT_INTENT_EMBED_MONTHLY_CAP_USD` | `0` | Cap mensual; `<=0` deshabilita. |
| `CHAT_INTENT_EMBED_PRICE_PER_MTOK` | `0` | Precio USD/1M tokens; `<=0` deshabilita. |
| `CHAT_INTENT_EMBED_THRESHOLD` | `0.45` | Coseno mínimo; debajo → keyword. |

`IntentEmbedEnabled()` es fail-closed: flag + key + model + base URL + cap > 0 + price > 0, y kill-switch apagado.

## Coste y cap

- Estimación de tokens: `len(text)/3 + 2` (sobreestimación deliberada).
- Reserva atómica en Mongo `intent_embed_usage` vía `llm.NewMongoStore`; se reconcilia con `usage.prompt_tokens` o `usage.total_tokens`.
- Al exceder el cap: `ErrEmbedCapExceeded` → fallback keyword + `chat_intent_embed_cap_exceeded_total`.
- Coste esperado: ~0.0000001–0.000001 USD/mensaje; ejemplo de cap `0.50 USD/mes`.

## Umbral y calibración

- Default `0.45` es un punto de partida, no una verdad calibrada.
- Calibrar con el proveedor real:
  - `CHAT_INTENT_EMBED_LIVE=1 go test ./internal/bot -run TestParaphraseAccuracyLive -v`
  - `go run ./cmd/botcheck --paraphrases --json`
- Criterios: accuracy global ≥ 85%, peor intent ≥ 70%, p99 < 800 ms.
- Si es/en requieren umbrales distintos, evolucionar a mapa por idioma sin cambiar el contrato.

## Métricas y logs

Métricas Prometheus:

- `chat_intent_embed_requests_total{outcome}` (`ok|below_threshold|error|cap_exceeded|kill_switch|disabled`)
- `chat_intent_fallback_total{reason}`
- `chat_intent_confidence` (histograma; expone `_bucket`)
- `chat_intent_embed_latency_ms`
- `chat_intent_embed_tokens_total`
- `chat_intent_embed_cap_exceeded_total`
- `chat_intent_embed_enabled` (0/1)

Logs redactados: solo `reason`, `lang`, `latency_ms` y `confidence` en fallback. **Nunca** se loguea `content`, URI con tokens ni body del proveedor. Errores HTTP solo exponen status.

## Dataset y PII

- `chat/testdata/intent-paraphrases.json`: 100 paráfrasis sintéticas, 50 es / 50 en, 10 intents reales, 10 casos por intent (5 por idioma), `split: test`.
- Sin PHI/PII: sin nombres, emails, teléfonos, fechas reales, diagnósticos ni datos de pacientes.
- No se usa contenido real de usuarios ni el seed de ~2500 citas como training data.
- `ml/registry` no contiene dataset etiquetado de intents de chat; no se usa.
- Datasets públicos solo como referencia de patrones, nunca como sustituto ni entrenamiento:
  - MASSIVE — https://github.com/alexa/massive — ~1M utterances, 51 idiomas; licencia declarada CC BY 4.0 (verificar antes de usar).
  - CLINC150 — https://github.com/clinc/oos-eval — ~23.7k utterances, inglés; licencia declarada CC BY 4.0 (verificar).
  - MTOP — https://github.com/facebookresearch/mtop — ~100k utterances, 6 idiomas; licencia declarada CC BY-NC 4.0 (verificar).

## Rollback y kill-switch

- Rollback: `CHAT_INTENT_EMBED_ENABLED=false` (default) y reiniciar. Sin flag, `NewEngine` no inyecta clasificador y el comportamiento es idéntico al keyword actual.
- Kill-switch: `CHAT_INTENT_KILL_SWITCH=true` y reiniciar; corta llamadas y usa keyword. El flag se lee al arranque.
- Cap: al exceder `CHAT_INTENT_EMBED_MONTHLY_CAP_USD`, cada mensaje cae a keyword y se incrementa la métrica de cap.

## Contrato `lang`

`useChat.js` y `?lang=` no cambian. El hub sigue tomando `lang` de la query y `Engine.Lang()` sigue devolviendo `en|es`. El clasificador usa `lang` como hint; si es desconocido, usa prototipos `any`.