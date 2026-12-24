# Registro de datasets de triage (con compuerta, sin datos commiteados)

Esta carpeta es solo un **contrato**. No hay dataset de triage en el repo y nada
se descarga automáticamente. La adquisición requiere aprobación humana y una
ruta separada de la base de datos de pacientes.

## Por qué los artefactos actuales no sirven

`ml/registry` contiene:

- `dataset-v0.1.0.jsonl` + manifest: benchmark de citas no-show.
- `demand-synthea.csv`: datos sintéticos de demanda.
- `demand-seed.csv`: semilla de demanda.
- `benchmark-v0.1.0.json`: resumen del benchmark supervisado.

Ninguno es un dataset síntoma -> urgencia. Las ~2500 citas seed son registros de
agenda, no etiquetas de triage.

## Fuentes candidatas

1. **CPT curados por expertos + escenarios sintéticos etiquetados por clínicos**
   - Preferida: escenarios solo con categorías, etiquetas ciegas de banda,
     reportar concordancia (Cohen's kappa).
   - Menor riesgo PII; sin restricciones externas de redistribución.
2. **Dataset público desidentificado de urgencias (p. ej. MIMIC-IV-ED)**
   - Requiere credenciales PhysioNet, aprobación IRB/DUA y cumplimiento de
     licencia.
   - Nunca mezclar con MongoDB de pacientes; ruta/BD separada.
   - Verificar términos de redistribución antes de copiar filas a `ml/registry`.

## Metadatos obligatorios de cualquier dataset aprobado

- `dataset_version`: `<dataset-version>`
- `provenance`: fuente, URL/licencia, fecha de adquisición, aprobación
- `license`: `<license id>` y restricciones
- `sha256`: `<checksum del JSONL solo con categorías>`
- `deidentification`: método, revisor y confirmación de ausencia de texto libre
  o PHI
- `rows`: solo `{"categories":["<closed enum>"],"label":"<band>"}`

## Calibración (tras adquisición aprobada)

```bash
cd chat
mkdir -p ../ml/reports
go run ./cmd/triagecalib -input <approved.jsonl> -dataset <dataset-version> -out ../ml/reports/triage_calibration_v0.1.0.md
```

`os.WriteFile` no crea directorios padre; crea `../ml/reports` antes de ejecutar
el reporte. El fixture demo incluido siempre debe reportarse como `DEMO-ONLY`.

Obtener la firma en `chat/docs/triage/CLINICIAN_SIGN_OFF-ES.md` y luego decidir
si se abren las compuertas (`CHAT_TRIAGE_ENABLED`, `ML_FEATURE_STORE_ENABLED`,
`CHAT_TRIAGE_DEADLINE`).