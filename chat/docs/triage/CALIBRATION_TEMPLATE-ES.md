# Plantilla de reporte de calibración de triage

> Ruta para un reporte real: `ml/reports/triage_calibration_v0.1.0.md`.
> Un reporte DEMO-ONLY no respalda despliegue.

- Versión del dataset: `<dataset-version>`
- Procedencia / checksum: `<ver ml/registry/triage/README-ES.md>`
- Versión del modelo: `triage.cpt.v0.1.0`
- Generado con: `go run ./cmd/triagecalib -input <approved.jsonl> -dataset <dataset-version>`
- N (muestras): `<n>`
- Regla de etiqueta / revisor: `<etiquetado ciego por clínico(s)>`
- Concordancia inter-evaluador (Cohen's kappa, si >1): `<kappa>`

## Métricas agregadas

- ECE (10 bins de confianza): `<ece>`
- Brier (confianza vs acierto): `<brier>`
- Cohen's kappa (predicción vs etiqueta): `<kappa>`

## Curva de confiabilidad (10 bins)

| Bin | Cantidad | Confianza media | Acierto |
|---|---:|---:|---:|
| [0.0, 0.1) | `<n>` | `<p>` | `<p>` |
| [0.1, 0.2) | `<n>` | `<p>` | `<p>` |
| [0.2, 0.3) | `<n>` | `<p>` | `<p>` |
| [0.3, 0.4) | `<n>` | `<p>` | `<p>` |
| [0.4, 0.5) | `<n>` | `<p>` | `<p>` |
| [0.5, 0.6) | `<n>` | `<p>` | `<p>` |
| [0.6, 0.7) | `<n>` | `<p>` | `<p>` |
| [0.7, 0.8) | `<n>` | `<p>` | `<p>` |
| [0.8, 0.9) | `<n>` | `<p>` | `<p>` |
| [0.9, 1.0] | `<n>` | `<p>` | `<p>` |

Diagrama opcional: `<ruta a PNG/SVG o "no generado">`.

## Matriz de confusión (filas = etiqueta, columnas = predicción)

| Etiqueta | self_care | routine | urgent | emergency |
|---|---:|---:|---:|---:|
| self_care | `<n>` | `<n>` | `<n>` | `<n>` |
| routine | `<n>` | `<n>` | `<n>` | `<n>` |
| urgent | `<n>` | `<n>` | `<n>` | `<n>` |
| emergency | `<n>` | `<n>` | `<n>` | `<n>` |

## Decisión de despliegue

- Precondiciones: gates de F-04, dataset aprobado, reporte revisado y firma
  clínica (`CLINICIAN_SIGN_OFF-ES.md`).
- Decisión: `<mantener CHAT_TRIAGE_ENABLED=false | habilitar hasta CHAT_TRIAGE_DEADLINE>`
- SHA-256 del reporte: `<sha256>`