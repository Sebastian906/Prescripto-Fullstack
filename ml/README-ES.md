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

conclusive: solo es true con source == "mongo" y consentimiento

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
