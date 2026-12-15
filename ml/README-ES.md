# ml/ — Python: experimentación y propiedad del modelo

Este paquete es **Python only**. No se añaden aquí `.ts`, `package.json` ni nada
que requiera Node: el TypeScript del piloto vive en `backend/src/ml-serving/`.

Versión en inglés: [`README.md`](./README.md).

## Frontera con el backend

| Dirección | Contrato |
| --- | --- |
| backend → ml | `registry/dataset-v0.1.0.jsonl` + `registry/dataset-v0.1.0.manifest.json` (IDs pseudonimizados, bandas, label; cero PHI) |
| ml → backend | `registry/model-v0.1.0.json` (coef/intercept/scaler/featureOrder/threshold) + `registry/metrics.json` + `registry/golden.json` |

El manifest acompaña al dataset con su mismo nombre (`<dataset>.manifest.json`):
así dos builds con `--out` distintos no se pisan.

`golden.json` es el guard anti-drift: `pipeline/check_artifact.py` (Python) y
`backend/src/ml-serving/score.spec.ts` (TS) deben dar la misma probabilidad. El
artefacto solo se escribe cuando el run es desplegable; el golden se escribe
siempre, también en los smoke tests.

## Setup

```bash
cd ml
python -m venv .venv
.venv/Scripts/activate        # Windows; en Linux: source .venv/bin/activate
pip install -r requirements-dev.txt   # runtime + jupyterlab
```

Regenerar el lock desde un entorno limpio, sin Jupyter y conservando los
marcadores de plataforma:

```bash
python -m venv .venv-lock
.venv-lock/Scripts/activate
pip install pip-tools
pip-compile --output-file requirements.lock.txt requirements.txt
```

.venv/, data/ y models/ están ignorados por .gitignore. De registry/
solo se ignoran los datasets (*.jsonl y *.manifest.json); el artefacto, las
métricas, el golden.json y el reporte del benchmark sí se versionan.

## Ejecución

```bash
# 0. Gates antes de cualquier conclusión (el seed vive en su propia base)
cd ../backend && pnpm ml:gates --json
# si el seed está en otra base: pnpm ml:gates --db prescripto_ml_dev --json

# 1. Backend produce el dataset (requiere gates G1/G2/G3 verdes)
cd ../backend && pnpm ml:dataset

# 2. Entrenar + exportar artefacto
cd ../ml
python pipeline/02_train.py --dataset registry/dataset-v0.1.0.jsonl --version v0.1.0

# 3. Verificar paridad Python/TS del artefacto
python pipeline/check_artifact.py registry/model-v0.1.0.json registry/golden.json

# 4. Benchmark de clasificadores (escribe registry/benchmark-v0.1.0.json)
python pipeline/04_benchmark.py --dataset registry/dataset-v0.1.0.jsonl --version v0.1.0
```

## Track de segmentación (K-Means offline)

`pipeline/segmentation/segment.py` agrupa **perfiles de cita previos a la
reserva**. Es offline y gated: solo lee un archivo de features producido por
`backend/scripts/segmentation-aggregate.ts` cuando `pnpm ml:gates` está verde y
`ML_SEGMENTATION_DRIVER=on`. El gate F-04 vive en
`backend/src/ml/segmentation/gate.ts` y no cambia.

### Features y encoding

| Feature | Encoding | Notas |
| --- | --- | --- |
| `timeBand` | one-hot (4) | morning/afternoon/evening/night |
| `weekday` | one-hot (7) | domingo=0, igual que `Date.getDay()` |
| `leadTimeDays` | binned + one-hot (6) | 0-1, 2-3, 4-7, 8-14, 15-30, 31+ días |
| `priorCount` | binned + one-hot (6) | 0, 1, 2-3, 4-7, 8-15, 16+ |
| `priorCancelRate` | binned + one-hot (5) | 0, 1-25%, 26-50%, 51-75%, 76-100% |
| `priorNoShowRate` | binned + one-hot (5) | mismos bordes que `priorCancelRate` |
| `speciality` | one-hot top-12 + `other` | allowlist del catálogo aplicada por el agregador |

La matriz resultante tiene 46 dimensiones con las 12 especialidades por defecto
(4 + 6 + 7 + 6 + 5 + 5 + 13).

**¿Por qué one-hot para `weekday`?** Es consistente con los demás bloques
categóricos, mantiene perfiles legibles ("sábado mañana cardiología") y no impone
una escala circular arbitraria a K-Means. Se consideró `sin/cos` (2 dims); es más
compacto, pero hace los perfiles más difíciles de explicar y no cambia la
geometría de distancias lo suficiente para justificar la indirección. Con el
volumen que exige el gate (>= 2000 filas), 7 dimensiones extra no son un
problema.

**¿Por qué bins fijos para el historial?** Los bordes fijos producen perfiles
estables y comparables entre corridas. Se consideraron bins por quantiles, pero
se mueven con los datos, hacen incomparables dos artefactos y pueden fusionar
pacientes raros de alto riesgo en la misma banda. Las tasas se recortan a
`[0, 1]`; un denominador cero (sin historial) es `0`, nunca `NaN`.

**Historial sin fuga.** `priorCount`, `priorCancelRate` y `priorNoShowRate` solo
cuentan desenlaces ya conocidos en el corte de predicción
(`scheduledAt - 48h`). Un desenlace entra al historial después de resolverse, así
que una fila nunca se ve a sí misma ni a una cita futura. El agregador proyecta
solo `docData.speciality`, nunca el snapshot completo. El archivo de features no
contiene `label`, `patientKey` ni `appointmentId`; la salida de Python tampoco.

**Perfiles de cluster.** Cada segmento incluye distribuciones de `weekday`,
`priorCount`, `priorCancelRate` y `priorNoShowRate`. `candidateNames` combina el
weekday dominante, la banda horaria, la especialidad, la banda de lead y la banda
de `priorCount`. `featureCoverage` reporta conteos por banda y `emptyBands` lista
cualquier banda con cero filas; una banda vacía es una señal de calidad de datos,
no un fallo duro.

### Ejecución

```bash
cd backend

# 1. Generar el reporte de gates. G1-G4 se miden aquí; G5 siempre sale
#    DESCONOCIDO porque este script no puede ejecutar pnpm. Mantén G5 en el
#    reporte: un G5 desconocido bloquea el gate de segmentación.
pnpm ml:gates --json > ../ml/gates.json

# 2. Verificación de tooling + atestación. Ejecuta los checks que nombra G5 y
#    registra la evidencia en la fila G5 del mismo reporte (status "PASA" y
#    el comando/run de CI). Un reporte generado por CI con evidencia G5
#    verificada también es válido. No elimines G5 ni saltes el gate.
pnpm lint
pnpm exec eslint "scripts/segmentation-aggregate.ts"
pnpm exec prettier --check "scripts/segmentation-aggregate.ts"
pnpm test
pnpm build
# Edita ../ml/gates.json: G5 -> { "id": "G5", "status": "PASA",
#   "evidence": "lint+test+build: <run-id>" }

# 3. Construir el archivo de features solo cuando G5 sea PASA en el reporte.
#    Por defecto: ../ml/registry/segmentation-features-v0.2.0.jsonl
#    PowerShell: $env:ML_SEGMENTATION_DRIVER="on"
ML_SEGMENTATION_DRIVER=on pnpm ml:segments:aggregate -- \
  --gates ../ml/gates.json --version v0.2.0

cd ../ml

# 4. Clusterizar (requiere un manifest gated con source=mongo)
python pipeline/segmentation/segment.py \
  --dataset registry/segmentation-features-v0.2.0.jsonl \
  --version v0.2.0
```

`check-ml-gates.ts` siempre emite `G5 = DESCONOCIDO`; es intencional. El
agregador sigue exigiendo que todos los gates requeridos estén en `PASA`, así
que el reporte debe llevar una atestación G5 verificada (manual tras los checks,
o de CI) antes de generar features. Eliminar G5 o relajar el gate no está
soportado.

`--smoke` corre todo el pipeline sobre un fixture. Exige `--out` fuera de
`registry/` y siempre escribe `conclusive: false`:

```bash
cd ml
python pipeline/segmentation/segment.py \
  --dataset /tmp/segmentation-ci.jsonl \
  --out /tmp/segmentation-ci.json \
  --smoke
```

El dataset necesita un `<stem>.manifest.json` hermano con `sha256` y
`gatesPassed`/`source`. Tests:

```bash
cd ml
python -m unittest discover -s tests -v
```

### Suficiencia de datos y datasets locales

- El fixture de CI tiene 180 filas: suficiente para ejercitar el método, no para
  concluir.
- El agregador excluye `isSynthetic=true` y los gates F-04 miden solo citas
  reales (`G1 >= 2000`). El seed sintético de 2.500 es matemáticamente
  suficiente para `K <= 8` (~312 filas/cluster), pero **no es admisible**: no
  puede hacer pasar G1/G2/G3 ni producir `conclusive: true`.
- Con 2.000 citas reales consentidas y 46 dimensiones, `K <= 8` da ~250
  filas/cluster, por encima de la heurística de 50. Si `emptyBands` no está
  vacío, recolecta más historial o fusiona bandas raras en un follow-up.
- **Datos externos ya locales (no usados por CI, nunca concluyentes):**
  - `data/KaggleV2-May-2016.csv` (110.527 filas, CC BY-SA 4.0) permite derivar
    `weekday`, `leadTimeDays`, `priorCount` y `priorNoShowRate` por `PatientId`.
    No permite derivar `timeBand` (sin hora del turno) ni `priorCancelRate` (sin
    timestamp de cancelación); `speciality` no existe y queda como `unknown`.
    Ver `data/README-ES.md` para el mapeo exacto.
  - `data/synthea/` (~5k encuentros, Apache-2.0, 100% sintético) no tiene label
    de no-show, así que no puede derivar `priorCancelRate`/`priorNoShowRate`.
    Sirve para volumen/forma.
  - Ambos son externos/sintéticos: nunca cuentan para F-04 y nunca producen un
    artefacto concluyente `source=mongo`. No los copies a `registry/`.

## Track de regresión de demanda / lead-time (separado del no-show)

Este track predice el **número de citas semanales por especialidad**. **No** es
el clasificador de no-show: no lee `registry/dataset-v0.1.0.jsonl`, no escribe
`model-*.json`, `metrics.json` ni `golden.json`, y no toca serving.

### 1. Dataset (backend, TS)

El builder vive en `backend/src/ml-serving/dataset/build-demand-dataset.ts`.
Reutiliza `cli.ts` (`parseArgs`, `mongoUri`, `sha256Hex`) y `consent-gate.ts`
(consentimiento `ml_training`). Es un script standalone, no un módulo NestJS.

```bash
cd backend

# Datos reales (excluye isSynthetic por defecto)
pnpm exec ts-node --transpile-only \
  src/ml-serving/dataset/build-demand-dataset.ts --version v0.1.0

# Seed sintético (2.500 citas, 180 días, base prescripto_ml_dev)
# PowerShell: $env:ML_SEED_ALLOW="true"
pnpm ml:seed
pnpm exec ts-node --transpile-only \
  src/ml-serving/dataset/build-demand-dataset.ts \
  --db prescripto_ml_dev --version seed --include-synthetic \
  --out ../ml/registry/demand-seed.csv
```

Salida por defecto: `ml/registry/demand-v0.1.0.csv` más el manifest hermano
`demand-v0.1.0.manifest.json` con `sha256`, filas, semanas, especialidades,
`source`, cobertura de consentimiento y `gitCommit` cuando esté disponible.

| columna | significado |
| --- | --- |
| `week_start` | lunes de la semana (ISO `YYYY-MM-DD`, UTC) |
| `speciality_slug` | especialidad del doctor (`doctors.speciality` → `specialities.slug`) |
| `y` | citas de esa especialidad en esa semana (target) |
| `lag_1_week`, `lag_2_week`, `lag_4_week` | conteos de semanas anteriores |
| `rolling_mean_4_week` | media de las 4 semanas anteriores |
| `week_of_year`, `month` | features de calendario derivadas de `week_start` |

Privacidad: solo se proyectan `userId` (para el gate de consentimiento),
`docId`, `slotDate`, `isSynthetic` y `docData.speciality`. Nombres, emails,
teléfonos, direcciones, notas y texto libre nunca se exportan. El builder aplica
una denylist y falla si aparece una columna prohibida. Las citas cuya
especialidad no se puede resolver se descartan.

Gate de consentimiento: misma regla que no-show (`ml_training` granted,
cobertura >= 95%). `--allow-partial-consent` permite construir para inspección,
pero el manifest sigue reportando la cobertura real.

Prerrequisito: la base destino debe tener `doctors` con `speciality` no vacía
(y, opcionalmente, documentos `specialities` que coincidan). Si no los tiene,
el dataset queda vacío por diseño.

### 2. Entrenamiento (Python)

```bash
cd ml
python pipeline/05_demand_regression.py \
  --input registry/demand-seed.csv \
  --output-report reports/demand_regression_report.md
```

- **Split temporal**: las semanas únicas se ordenan y se cortan al 80%; nunca
  un `train_test_split` aleatorio.
- Modelos: `LinearRegression` y `Ridge(alpha=1.0)` (con `StandardScaler`).
- Baselines: `naive_last_value` (`lag_1_week`) y `naive_mean` (media de train por
  especialidad, media global como fallback).
- Métricas: MAE, RMSE, R2.
- `speciality_slug` se codifica one-hot; las columnas no vistas en test se
  rellenan con 0.
- Si un CSV externo no trae columnas lag, el pipeline las recalcula desde `y`
  con `shift` (solo pasado).

### 3. Recomendación de datos

Con ~2.500 citas en ~180 días (~26 semanas), la serie semanal por especialidad
puede quedar por debajo de 30 puntos y ser muy dispersa. La agregación semanal
es preferible a la diaria, pero para conclusiones honestas hace falta más
volumen:

- **Synthea** — https://github.com/synthetichealth/synthea — generar una
  población mayor y agregar `encounters.csv` por `ENCOUNTERCLASS`/`DESCRIPTION`
  y semana. El sample local en `ml/data/synthea/` tiene ~5k encuentros.
- **NHS Open Data / OpenPrescribing** — https://openprescribing.net/ —
  actividad asistencial agregada por organización y periodo.
- **data.gov / Kaggle** — buscar "hospital appointments demand" o
  "outpatient appointments".
- **Kaggle "Medical Appointment No Shows"** — solo referencia de estructura; su
  target es no-show, no demanda. No se usa aquí.

Este track **no** forma parte del clasificador de no-show.

## Benchmark (v0.1.0)

pipeline/04_benchmark.py compara ocho clasificadores sobre **el mismo**
dataset, features, split, seed y holdout que el baseline. Reutiliza
design_matrix, group_masks, scores y youden_threshold de 02_train.py
(cargado por ruta, porque el nombre del archivo no es importable). No exporta
ningún modelo ni toca artefactos de serving.

- Modelos: logistic, knn, svm, decision_tree, random_forest,
hist_gradient_boosting, gaussian_nb, dummy.
- Split: paciente-nivel 70/15/15 (group_masks), 5-fold StratifiedGroupKFold
sobre train+validation, seed=42.
- Modelo final: ajustado únicamente con los datos de entrenamiento; umbral (Youden) determinado solo con los datos de validación;
el conjunto de prueba (holdout) se evalúa una sola vez, de modo que el umbral nunca utiliza una fila con la que el modelo haya sido entrenado.
- Por modelo: AUC, PR-AUC, Brier, precision, recall, F1, matriz de confusión,
media/desvío de CV, segundos de fit/predict, class_weight y método de
calibración.
- Bootstrap: 1000 remuestreos por paciente sobre el holdout, IC95 de la
diferencia de AUC frente a logistic.
- Privacidad: el JSON solo contiene agregados — ni filas ni claves de paciente.

Calibración: SVM usa Platt (`CalibratedClassifierCV(sigmoid, ensemble=False)`); KNN y GaussianNB se reportan
sin calibrar y su Brier es el diagnóstico. Solo se usa
class_weight='balanced' (nativo de sklearn, sin dependencias nuevas).

**Decisión (provisional).** Corrida: 2 500 citas sintéticas
(`source=synthetic`, sha256 del dataset `aa2879bc…`), holdout n=394, seed 42,
`gatesGreen=false`. Ningún challenger clasificó: AUC holdout de logistic
0.4591; la mejor diferencia fue SVM (+0.0449) pero su IC95 bootstrap cruza el
cero ([-0.0204, +0.1024]). Todos los modelos quedan en AUC ≈ 0.46–0.50 y
Dummy = 0.5000: el generador sintético no contiene señal aprendible de no-show.

Veredicto: **mantener Logistic**. Esta corrida valida el pipeline, no la
hipótesis. Repetir con >= 2000 citas reales y gates verdes antes de tratar las
cifras como evidencia. No se abre issue de serving.

**Conclusivo.** Solo es true con source == "mongo" y consentimiento

>= 95 % (y sin --smoke). Un dataset sintético o externo produce un reporte
 completo pero marcado conclusive: false y gatesGreen: false; sus cifras son
 de referencia, no sostienen la decisión.

--smoke --out <tmp> corre todo el pipeline sobre un fixture y nunca escribe
dentro de registry/.

## Datos locales (nunca versionados)

data/ solo contiene datasets locales. Ver data/README.md para procedencia,
hashes, licencia y el mapeo de columnas. Esas filas son externas o sintéticas:
nunca cuentan para el trigger de F-04 y nunca producen un artefacto desplegable.

## Reglas

- deployable: true solo si el hold-out AUC de la logística >= 0.70, source == "mongo" y cobertura de consentimiento >= 95%.
- La firma humana va en metrics.json > signOff; sin ella el backend no puntúa.
- Prohibido usar Gender, Neighbourhood, Age ni cualquier texto libre como feature (el notebook antiguo los usaba: corregido en 02_train.py).
- Redes neuronales solo si neuralNetEscalationAllowed: true (LR CV AUC < 0.68).
- El benchmark nunca exporta modelo: 04_benchmark.py es de solo lectura respecto a serving.
- F-04 (feature store) se queda en espera: revisar docs/ARCHITECTURE-ES.md.
