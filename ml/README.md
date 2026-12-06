# ml/ — Python: experimentation and model ownership

This package is **Python only**. No `.ts`, no `package.json`, nothing that needs
Node: the pilot's TypeScript lives in `backend/src/ml-serving/`.

Spanish version: [`README-ES.md`](./README-ES.md).

## Boundary with the backend

| Direction | Contract |
| --- | --- |
| backend → ml | `registry/dataset-v0.1.0.jsonl` + `registry/dataset-v0.1.0.manifest.json` (pseudonymized IDs, bands, label; zero PHI) |
| ml → backend | `registry/model-v0.1.0.json` (coef/intercept/scaler/featureOrder/threshold) + `registry/metrics.json` + `registry/golden.json` |

The manifest sits next to the dataset under the same stem
(`<dataset>.manifest.json`), so two builds with different `--out` do not
overwrite each other.

`golden.json` is the anti-drift guard: `pipeline/check_artifact.py` (Python) and
`backend/src/ml-serving/score.spec.ts` (TS) must return the same probability.
The artifact is written only when a run is deployable; the golden file is always
written, smoke tests included.

## Setup

```bash
cd ml
python -m venv .venv
.venv/Scripts/activate        # Windows; on Linux: source .venv/bin/activate
pip install -r requirements-dev.txt   # runtime + jupyterlab
```

Regenerate the lock from a clean environment, without Jupyter, keeping the
platform markers:

```bash
python -m venv .venv-lock
.venv-lock/Scripts/activate
pip install pip-tools
pip-compile --output-file requirements.lock.txt requirements.txt
```

.venv/, data/ and models/ are gitignored — except the READMEs inside
data/ (data/*, !data/README.md, !data/README-ES.md). Under registry/,
only datasets are ignored (*.jsonl, *.manifest.json); the artifact, the
metrics and golden.json are versioned.

## Run

```bash
## 1. Backend produces the dataset (requires gates G1/G2/G3 green)
cd ../backend && pnpm ml:gates --json   # must be green before any conclusion
cd ../backend && pnpm ml:dataset


## 2. Train + export the artifact
cd ../ml
python pipeline/02_train.py --dataset registry/dataset-v0.1.0.jsonl --version v0.1.0

## 3. Verify Python/TS parity of the artifact
python pipeline/check_artifact.py registry/model-v0.1.0.json registry/golden.json

## 4. Benchmark the classifiers (writes registry/benchmark-v0.1.0.json)
python pipeline/04_benchmark.py --dataset registry/dataset-v0.1.0.jsonl --version v0.1.0
```

## Demand / Lead-Time Regression Track (separate from no-show)

This track predicts **weekly appointment count per speciality**. It is **not**
the no-show classifier: it does not read `registry/dataset-v0.1.0.jsonl`, does
not write `model-*.json`, `metrics.json` or `golden.json`, and does not touch
serving.

### 1. Dataset (backend, TS)

The builder lives in `backend/src/ml-serving/dataset/build-demand-dataset.ts`.
It reuses `cli.ts` (`parseArgs`, `mongoUri`, `sha256Hex`) and `consent-gate.ts`
(`ml_training` consent). It is a standalone script, not a NestJS module.

```bash
cd backend

# Real data (excludes isSynthetic by default)
pnpm exec ts-node --transpile-only \
  src/ml-serving/dataset/build-demand-dataset.ts --version v0.1.0

# Synthetic seed (2,500 appointments, 180 days, DB prescripto_ml_dev)
# PowerShell: $env:ML_SEED_ALLOW="true"
pnpm ml:seed
pnpm exec ts-node --transpile-only \
  src/ml-serving/dataset/build-demand-dataset.ts \
  --db prescripto_ml_dev --version seed --include-synthetic \
  --out ../ml/registry/demand-seed.csv
```

Default output: `ml/registry/demand-v0.1.0.csv` plus the sibling manifest
`demand-v0.1.0.manifest.json` with `sha256`, rows, weeks, specialities,
`source`, consent coverage and `gitCommit` when available.

| column | meaning |
| --- | --- |
| `week_start` | Monday of the week (ISO `YYYY-MM-DD`, UTC) |
| `speciality_slug` | doctor speciality (`doctors.speciality` → `specialities.slug`) |
| `y` | appointments for that speciality in that week (target) |
| `lag_1_week`, `lag_2_week`, `lag_4_week` | previous weeks' counts |
| `rolling_mean_4_week` | mean of the previous 4 weeks |
| `week_of_year`, `month` | calendar features from `week_start` |

Privacy: only `userId` (for the consent gate), `docId`, `slotDate`,
`isSynthetic` and `docData.speciality` are projected. Names, emails, phones,
addresses, notes and free text are never exported. The builder applies a
denylist and fails if a forbidden column appears. Appointments whose
speciality cannot be resolved are dropped.

Consent gate: same rule as no-show (`ml_training` granted, coverage >= 95%).
`--allow-partial-consent` allows building for inspection, but the manifest
still reports the real coverage.

Prerequisite: the target DB must have `doctors` with a non-empty `speciality`
(and, optionally, matching `specialities` documents). If it does not, the
dataset is empty by design.

### 2. Training (Python)

```bash
cd ml
python pipeline/05_demand_regression.py \
  --input registry/demand-seed.csv \
  --output-report reports/demand_regression_report.md
```

- **Time split**: unique weeks are sorted and cut at 80%; never a random
  `train_test_split`.
- Models: `LinearRegression` and `Ridge(alpha=1.0)` (with `StandardScaler`).
- Baselines: `naive_last_value` (`lag_1_week`) and `naive_mean` (train mean per
  speciality, global mean as fallback).
- Metrics: MAE, RMSE, R2.
- `speciality_slug` is one-hot encoded; unseen test columns are filled with 0.
- If an external CSV has no lag columns, the pipeline recomputes them from `y`
  with `shift` (past only).

### 3. Data recommendation

With ~2,500 appointments over ~180 days (~26 weeks), the weekly series per
speciality can fall below 30 points and be very sparse. Weekly aggregation is
preferable to daily, but honest conclusions need more volume:

- **Synthea** — https://github.com/synthetichealth/synthea — generate a larger
  population and aggregate `encounters.csv` by `ENCOUNTERCLASS`/`DESCRIPTION`
  and week. The local sample in `ml/data/synthea/` has ~5k encounters.
- **NHS Open Data / OpenPrescribing** — https://openprescribing.net/ —
  aggregated care activity by organisation and period.
- **data.gov / Kaggle** — search "hospital appointments demand" or
  "outpatient appointments".
- **Kaggle "Medical Appointment No Shows"** — structure reference only; its
  target is no-show, not demand. It is not used here.

This track **is not** part of the no-show classifier.

## Benchmark (v0.1.0)

pipeline/04_benchmark.py compares eight classifiers on the same dataset,
features, split, seed and holdout as the baseline. It reuses design_matrix,
group_masks, scores and youden_threshold from 02_train.py (loaded by
path, since the filename is not importable). No model is exported and no
serving artifact is touched.

- Models: logistic, knn, svm, decision_tree, random_forest,
hist_gradient_boosting, gaussian_nb, dummy.
- Split: patient-level 70/15/15 (group_masks), 5-fold StratifiedGroupKFold
on train+validation, seed=42.
- Final model: fit on train only; threshold (Youden) on validation only;
holdout is scored once, so the threshold never uses a row the model trained on.
- Reported per model: AUC, PR-AUC, Brier, precision, recall, F1, confusion,
CV mean/std, fit/predict seconds, class_weight, calibration method.
- Bootstrap: 1000 resamples by patient over the holdout, 95% CI of the AUC
delta vs. logistic.
- Privacy: the JSON contains aggregates only — no rows, no patient keys.

Calibration: SVM uses Platt scaling (`CalibratedClassifierCV(sigmoid, ensemble=False)`); KNN and GaussianNB
are reported uncalibrated and their Brier score is the diagnostic. Only
class_weight='balanced' is used (sklearn native, no new dependency).

**Decision (provisional).** Run: 2,500 synthetic appointments
(`source=synthetic`, dataset sha256 `aa2879bc…`, split sha256 `40373e30…`),
train/validation/holdout 1754/352/394, seed 42, `gatesGreen=false`. No
challenger qualified: logistic holdout AUC 0.4671; the best delta was SVM
(+0.0381) but its bootstrap CI95 spans zero ([-0.0273, +0.0953]). Every model
sits at AUC ≈ 0.45–0.51 and Dummy = 0.5000 with the best Brier (0.2323 vs
0.2547), i.e. the synthetic generator carries no learnable no-show signal.

Verdict: **keep Logistic**. This run validates the pipeline, not the
hypothesis. Re-run on >= 2000 real appointments with green gates before
treating the numbers as evidence. No serving issue is opened.

--smoke --out <tmp> runs the whole pipeline on a fixture and never writes
inside registry/.

`conclusive` is `true` only with `source == "mongo"`, at least 2000 rows
(`dataset.nRows`), consent >= 95%, a gate report with `blocked: false` passed
via `--gates <output-of-pnpm-ml:gates-json>`, and no `--smoke`. A synthetic or
external dataset still produces a full report, but marked `conclusive: false`
and `gatesGreen: false`: those numbers are reference only and cannot support the
decision.

## Local data (never versioned)
data/ holds local datasets only. See data/README.md (./data/README.md) for
provenance, hashes, license and the column mapping. Those rows are external or
synthetic: they never count toward the F-04 trigger and can never produce
a deployable artifact.

## Rules
- deployable: true only if the logistic hold-out AUC >= 0.70, source == "mongo" and consent coverage >= 95%.
- The human signature lives in metrics.json > signOff; without it the backend does not score.
- Using Gender, Neighbourhood, Age or any free text as a feature is forbidden (the old notebook did; fixed in 02_train.py).
- Neural nets only if neuralNetEscalationAllowed: true (LR CV AUC < 0.68).
- The benchmark never exports a model: 04_benchmark.py is read-only with respect to serving.
- F-04 (feature store) stays in icebox: see docs/ARCHITECTURE.md.