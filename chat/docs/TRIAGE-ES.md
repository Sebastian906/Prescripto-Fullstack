# Triage bayesiano de urgencia con compuerta (diferido)

Estado: **CON COMPUERTA / DIFERIDO**. F-04 está reportado como completo por el
responsable, pero este módulo requiere un informe de calibración aprobado y la
firma de un clínico sobre las bandas antes de abrir las compuertas de ejecución.

## Alcance

- Red naive-Bayes pequeña de solo presencia: categorías cerradas de síntomas ->
  banda ordinal de urgencia. Solo prioriza; nunca diagnostica ni indica dosis.
- Fuera de alcance: MDP, HMM, RL, nodos de texto libre, enfermedades nombradas,
  prescripciones.
- No se añade ruta API/WS. El único hook de ejecución está en la rama
  `contextualFallback` de `chat/internal/bot/engine.go`.

## Categorías cerradas (12, `snake_case`)

`fever`, `cough`, `dyspnea`, `chest_pain`, `abdominal_pain`, `headache`,
`dizziness`, `nausea_vomiting`, `diarrhea`, `rash`, `injury_trauma`,
`mental_status_change`.

Los valores desconocidos se rechazan (`ErrUnknownCategory`). Las filas de
calibración usan solo estos enums; `content` en bruto está prohibido.

## Bandas de urgencia (ordinales)

`self_care` < `routine` < `urgent` < `emergency`. Son prioridades, no
diagnósticos. Contrato de salida:

```json
{
  "band": "urgent",
  "confidence": 0.42,
  "categories": ["chest_pain"],
  "handoff_offered": true,
  "diagnoses": null,
  "doses": null,
  "model_version": "triage.cpt.v0.1.0"
}
```

## Red bayesiana

- Nodos: band latente (4 valores) + 12 nodos binarios de categoría.
- Aristas: band -> category (independencia condicional naive-Bayes).
- CPT: priors y verosimilitudes curados por expertos en
`chat/internal/triage/network.go`; no aprendidos (no existe dataset etiquetado
de triage en ml/registry).
- Versionado: `triage.ModelVersion = "triage.cpt.v0.1.0"`. Cualquier cambio de
CPT sube la versión y exige nueva calibración + firma clínica.
- Inferencia determinista en espacio logarítmico; orden canónico de categorías.

## Compuertas de ejecución (fail-closed)

`triage.MaybeUrgency` es no-op salvo que se cumplan **todas**:

1. `CHAT_TRIAGE_ENABLED=true`
2. `ML_FEATURE_STORE_ENABLED=true`
3. `CHAT_TRIAGE_DEADLINE` sea RFC3339 válido y futuro

`cmd/server` conecta triage.SetGate(cfg.TriageActive). Sin compuerta
configurada (botcheck, tests, entorno por defecto), el hook devuelve ok=false
y el fallback por keywords queda idéntico. Cuando está abierta y hay categorías,
el texto se sustituye por una sugerencia de banda más la oferta localizada de
hablar con un administrador.

## Controles PII

- La inferencia acepta solo categorías cerradas.
- `MatchCategories` es la única función que lee texto de usuario; corre en
memoria en el borde del chat, devuelve enums y no registra ni almacena nada.
- Las muestras de calibración contienen solo categorías + etiqueta. Nunca
content, nombres, ids, tokens ni PHI. Separa cualquier export real de la BD
de pacientes.
- No registrar categorías asociadas a `userId`.

## Harness de calibración

```bash
cd chat
mkdir -p ../ml/reports
go run ./cmd/triagecalib -input testdata/triage_demo_samples.jsonl -dataset DEMO-ONLY
go run ./cmd/triagecalib -input <approved.jsonl> -dataset <dataset-version> -out ../ml/reports/triage_calibration_v0.1.0.md
```

`triagecalib` usa `os.WriteFile` y no crea directorios padre; crea
`../ml/reports` primero. Un `-dataset` distinto de `DEMO-ONLY` exige `-input`
explícito, y el fixture demo incluido siempre debe reportarse como `DEMO-ONLY`.

`testdata/triage_demo_samples.jsonl` son datos sintéticos de demostración.
Cualquier reporte generado con ellos es **DEMO-ONLY** y no respalda despliegue.
Plantilla: `chat/docs/triage/CALIBRATION_TEMPLATE-ES.md`. Ruta de reporte real:
`ml/reports/triage_calibration_v0.1.0.md`.

## Límite de validación para el despliegue

La calibración por categorías no valida el extractor mensaje -> categoría ni el
consejo renderizado. Antes de abrir las compuertas, probar el límite de
extracción con negaciones explícitas, incertidumbre y contracciones (por
ejemplo `No chest pain`, `no responde`, `can't breathe`) y verificar que la ruta
activa nunca presente un síntoma negado como urgencia positiva. Mantener las
compuertas cerradas hasta registrar esta validación y la firma clínica.

## Dataset

`ml/registry` contiene no-show, Synthea sintético, demand seed y benchmark
v0.1.0. Ninguno es un dataset síntoma -> urgencia; las ~2500 citas seed son
registros de agenda. Ver `ml/registry/triage/README-ES.md`.

## Verificación CI

```bash
cd chat
gofmt -l .
go vet ./...
go test ./internal/... ./cmd/...
go run ./cmd/botcheck --json
```

No se modifica ningún paquete JS.