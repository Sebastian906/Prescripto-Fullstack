# Embeddings de intents del chat (A-04)

> Fuente de verdad de la ruta opcional de embeddings para intents. Documento rastreado.
> Espejo en inglés: `CHAT-INTENT.md`.

## Decisión

`chat/internal/bot` mantiene el clasificador keyword actual (`classify`) como fallback y añade una ruta opcional embedding-first:

1. `Engine.ProcessContext()` detecta comandos exactos de UI (`main_menu`, `hello`, `cancel`, etc.) y los resuelve por keyword sin llamada API.
2. Las solicitudes explícitas de soporte humano (`contact_admin` según keywords) se resuelven de forma determinista antes de los embeddings, para que el ranking del modelo nunca reemplace el handoff a admin.
3. Para el resto, si `CHAT_INTENT_EMBED_ENABLED=true` y la configuración está completa, redacta PII con `rag.Redact` y llama **una vez** a `POST {CHAT_INTENT_EMBED_BASE_URL}/embeddings` con el texto redactado.
4. Calcula coseno contra prototipos por intent (`en`, `es`, `any`) y toma el máximo.
5. Si `score >= CHAT_INTENT_EMBED_THRESHOLD`, usa ese intent. Si está por debajo, falla la llamada, se alcanza el cap o el kill-switch está activo, ejecuta exactamente `classify()` keyword sobre el mensaje original.

## Ruta elegida: API (B)

Se descartó in-process con ONNX Runtime + MiniLM porque el repo no tiene runtime de inferencia, el binding Go requiere cgo y una librería nativa por SO, y el modelo pesa ~100 MB; eso complica CI (`ubuntu-latest`) y el build local Windows. La ruta API reutiliza el patrón OpenAI-compatible existente, con cap mensual, ledger Mongo, timeout y degradación.

## Modelo y prototipos

- Valores por defecto en código: `text-embedding-3-small` (OpenAI-compatible, ~$0.02/1M tokens). La configuración calibrada en vivo usa Gemini `gemini-embedding-001` con `CHAT_INTENT_EMBED_DIMENSIONS=768`; recalibrar el umbral al cambiar de proveedor o modelo.
- Anclas: `chat/internal/bot/intent_embed_assets/anchors.json`, 9 intents accionables x 2 idiomas x 4 frases sintéticas = 72.
- Al arrancar se hace una llamada batch con las 72 anclas; se promedian vectores por `(lang, intent)` y se normalizan L2. Se genera `any` como media de `en`/`es`.
- No se versionan vectores específicos de modelo; se derivan en runtime con el mismo modelo configurado, evitando mismatch de dimensión/modelo.
- No hay training from scratch, GPU ni fine-tuning.
- Se omite el tiny logistic head: no hay dataset etiquetado real y coseno + umbral es suficiente y calibrable. Si en el futuro hay un dataset real, el head puede usar las 9 similitudes como features.

## Intents

El repo define 10 intents reales de clasificación: 9 accionables + `fallback`. El issue A-04 menciona "11 intents"; `IntentRAGAnswer` existe en `assistant.go` como marca de respuesta RAG, no lo produce `classify()`. No se inventó un 11.º intent de clasificación. La suite cubre los 10 reales (10 casos por intent, 5 por idioma). Si se especifica un 11.º intent de clasificación, agregar su constante, anclas, casos del fixture y eval en conjunto.

## Variables de entorno

| VAR | Default | Comportamiento |
|---|---|---|
| `CHAT_INTENT_EMBED_ENABLED` | `false` | Rollback a keyword-only. |
| `CHAT_INTENT_KILL_SWITCH` | `false` | Corta la ruta de embeddings. |
| `CHAT_INTENT_EMBED_API_KEY` | `""` | Bearer token; vacío deshabilita. |
| `CHAT_INTENT_EMBED_BASE_URL` | `https://api.openai.com/v1` | Base OpenAI-compatible. |
| `CHAT_INTENT_EMBED_MODEL` | `text-embedding-3-small` | Modelo de embeddings. |
| `CHAT_INTENT_EMBED_DIMENSIONS` | `0` | `0` omite el parámetro; usar `768` en la configuración Gemini calibrada. |
| `CHAT_INTENT_EMBED_TIMEOUT_MS` | `800` | Timeout HTTP. |
| `CHAT_INTENT_EMBED_MONTHLY_CAP_USD` | `0` | Cap mensual; `<=0` deshabilita. |
| `CHAT_INTENT_EMBED_PRICE_PER_MTOK` | `0` | Precio USD/1M tokens; `<=0` deshabilita. |
| `CHAT_INTENT_EMBED_THRESHOLD` | `0.695` | Coseno mínimo; debajo -> keyword. |

`IntentEmbedEnabled()` es fail-closed: flag + key + model + base URL + cap > 0 + price > 0, y kill-switch apagado.

## Coste y cap

- Estimación de tokens: `len(text)/3 + 2` (sobreestimación deliberada).
- Reserva atómica en Mongo `intent_embed_usage` vía `llm.NewMongoStore`; se reconcilia con `usage.prompt_tokens` o `usage.total_tokens`.
- Al exceder el cap: `ErrEmbedCapExceeded` -> fallback keyword + `chat_intent_embed_cap_exceeded_total`.
- El guard es un cap de presupuesto best-effort del lado de la aplicación, no un límite duro del proveedor. Una solicitud aceptada por el proveedor cuya respuesta se pierde o vence por timeout puede facturarse aunque la reserva ya se haya liberado. Mantener un presupuesto/límite duro del proveedor como techo externo y configurar este cap por debajo. Un `PRICE_PER_MTOK` subestimado o un ajuste fallido del ledger también pueden hacer que el gasto real se separe del ledger local. Los fallos de ajuste del ledger se registran sin contenido.
- Coste esperado: ~0.0000001-0.000001 USD/mensaje; ejemplo de cap `0.50 USD/mes`.

## Umbral y calibración

- Default `0.695`, alineado en `DefaultIntentEmbedThreshold`, `config.go` y este documento.
- Calibrado con Gemini `gemini-embedding-001` (`dimensions=768`) sobre el fixture sintético de 100 casos: accuracy `0.960` (96/100), peor intent payment `0.800`, p99 `428 ms`, 0 errores de embedding.
- Recalibrar con el proveedor real antes de cambiar de modelo, dimensiones o proveedor:
  - `CHAT_INTENT_EMBED_LIVE=1 go test ./internal/bot -run TestParaphraseAccuracyLive -v`
  - `go run ./cmd/botcheck --paraphrases --json`
- Criterios: accuracy global >= 85%, peor intent >= 70%, p99 < 800 ms, 0 errores.
- Si es/en requieren umbrales distintos, evolucionar a un mapa por idioma sin cambiar el contrato.

## Métricas y logs

Métricas Prometheus:

- `chat_intent_embed_requests_total{outcome}` (`ok|below_threshold|error|cap_exceeded|kill_switch|disabled`)
- `chat_intent_fallback_total{reason}`
- `chat_intent_confidence` (histograma; expone `_bucket`)
- `chat_intent_embed_latency_ms`
- `chat_intent_embed_tokens_total`
- `chat_intent_embed_cap_exceeded_total`
- `chat_intent_embed_enabled` (0/1)

Logs redactados: solo `reason`, `lang`, `latency_ms` y `confidence` en fallback. **Nunca** se registra `content`, URI con tokens ni body del proveedor. Los errores HTTP exponen solo el status; los errores de transporte exponen solo `timeout`, `canceled` o `transport error` (nunca la URL del endpoint).

## Dataset y PII

- `chat/testdata/intent-paraphrases.json`: 100 paráfrasis sintéticas, 50 es / 50 en, 10 intents reales, 10 casos por intent (5 por idioma), `split: test`.
- Sin PHI/PII: sin nombres, emails, teléfonos, fechas reales, diagnósticos ni datos de pacientes.
- No se usa contenido real de usuarios ni el seed de ~2500 citas como training data.
- `ml/registry` no contiene dataset etiquetado de intents de chat; no se usa.
- El texto del usuario que se envía al proveedor de embeddings se redacta primero con `rag.Redact` (placeholders para email, CURP, RFC, NSS, ID de cita, tarjeta, teléfono y fecha de nacimiento); el texto original queda local para el fallback keyword. Los nombres y direcciones en texto libre no son regex-ables de forma fiable, así que no deben enviarse al proveedor fuera del techo de redacción.
- Datasets públicos solo como referencia de patrones, nunca como sustituto ni entrenamiento:
  - MASSIVE — https://github.com/alexa/massive — ~1M utterances, 51 idiomas; licencia reportada CC BY 4.0 (verificar antes de usar).
  - CLINC150 — https://github.com/clinc/oos-eval — ~23.7k utterances, inglés; licencia CC BY 3.0 (el `LICENSE` del repositorio es CC BY 3.0 Unported).
  - MTOP — https://fb.me/mtop_dataset (redirige a https://dl.fbaipublicfiles.com/mtop/mtop.zip), paper https://arxiv.org/abs/2008.09335 — ~100k utterances, 6 idiomas; la antigua URL `github.com/facebookresearch/mtop` ya no existe y los espejos en Hugging Face indican CC BY-SA 4.0 (verificar antes de usar).

## Rollback y kill-switch

- Rollback: `CHAT_INTENT_EMBED_ENABLED=false` (default) y reiniciar. Sin flag, `NewEngine` no inyecta clasificador y el comportamiento es idéntico al keyword actual.
- Kill-switch: `CHAT_INTENT_KILL_SWITCH=true` y reiniciar; corta llamadas y usa keyword. El flag se lee al arranque.
- Cap: al exceder `CHAT_INTENT_EMBED_MONTHLY_CAP_USD`, cada mensaje cae a keyword y se incrementa la métrica de cap.

## Contrato `lang`

`useChat.js` y `?lang=` no cambian. El hub sigue tomando `lang` de la query y `Engine.Lang()` sigue devolviendo `en|es`. El clasificador usa `lang` como hint; si es desconocido, usa prototipos `any`.
