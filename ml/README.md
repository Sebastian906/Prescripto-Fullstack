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

## Segmentation track (offline K-Means)

`pipeline/segmentation/segment.py` clusters **pre-booking appointment profiles**.
It is offline and gated: it only reads a feature file produced by
`backend/scripts/segmentation-aggregate.ts` after `pnpm ml:gates` is green and
`ML_SEGMENTATION_DRIVER=on`. The F-04 gate lives in
`backend/src/ml/segmentation/gate.ts` and is unchanged.

### Features and encoding

| Feature | Encoding | Notes |
| --- | --- | --- |
| `timeBand` | one-hot (4) | morning/afternoon/evening/night |
| `weekday` | one-hot (7) | Sunday=0, matching `Date.getDay()` |
| `leadTimeDays` | binned + one-hot (6) | 0-1, 2-3, 4-7, 8-14, 15-30, 31+ days |
| `priorCount` | binned + one-hot (6) | 0, 1, 2-3, 4-7, 8-15, 16+ |
| `priorCancelRate` | binned + one-hot (5) | 0, 1-25%, 26-50%, 51-75%, 76-100% |
| `priorNoShowRate` | binned + one-hot (5) | same edges as `priorCancelRate` |
| `speciality` | one-hot top-12 + `other` | catalog allowlist applied by the aggregate |

The resulting matrix has 46 dimensions with the default 12 specialities
(4 + 6 + 7 + 6 + 5 + 5 + 13).

**Why one-hot for `weekday`?** It matches the other categorical blocks, keeps
profiles readable ("Saturday morning cardiology"), and does not impose an
arbitrary circular scale on K-Means. Cyclic `sin/cos` (2 dims) was considered;
it is more compact but makes cluster profiles harder to explain and does not
change the distance geometry enough to justify the extra indirection. At the
gate's >= 2000 rows, 7 extra dimensions are not a volume problem.

**Why fixed bins for the history features?** Fixed edges produce stable,
comparable profiles across runs. Quantile bins were considered, but they move
with the data, make two artifacts incomparable, and can merge rare high-risk
patients into the same band. Rates are clipped to `[0, 1]`; a zero denominator
(no prior history) is `0`, not `NaN`.

**Leakage-safe history.** `priorCount`, `priorCancelRate` and
`priorNoShowRate` only count outcomes already known at the prediction cutoff
(`scheduledAt - 48h`). An outcome enters the history after it is resolved, so a
row never sees itself or a future appointment. The aggregate projects only
`docData.speciality`, never the full snapshot. The feature file contains no
`label`, `patientKey` or `appointmentId`; the Python output contains none either.

**Cluster profiles.** Each segment includes `weekday`, `priorCount`,
`priorCancelRate` and `priorNoShowRate` distributions. `candidateNames` combines
the dominant weekday, time band, speciality, lead band and prior-count band.
`featureCoverage` reports counts per band and `emptyBands` lists any band with
zero rows; an empty band is a data-quality signal, not a hard failure.

### Run

```bash
cd backend

# 1. Generate the gate report. G1-G4 are measured here; G5 is always
#    DESCONOCIDO because this script cannot run pnpm. Keep G5 in the report:
#    an unknown G5 blocks the segmentation gate.
pnpm ml:gates --json > ../ml/gates.json

# 2. Tooling verification + attestation. Run the checks named by G5, then
#    record the evidence in the G5 row of the same report (status "PASA" and
#    the command/CI run). A CI-generated report with verified G5 evidence is
#    also valid. Do not remove G5 or bypass the gate.
pnpm lint
pnpm exec eslint "scripts/segmentation-aggregate.ts"
pnpm exec prettier --check "scripts/segmentation-aggregate.ts"
pnpm test
pnpm build
# Edit ../ml/gates.json: G5 -> { "id": "G5", "status": "PASA",
#   "evidence": "lint+test+build: <run-id>" }

# 3. Build the feature file only after G5 is PASA in the report.
#    Default: ../ml/registry/segmentation-features-v0.2.0.jsonl
#    PowerShell: $env:ML_SEGMENTATION_DRIVER="on"
ML_SEGMENTATION_DRIVER=on pnpm ml:segments:aggregate -- \
  --gates ../ml/gates.json --version v0.2.0

cd ../ml

# 4. Cluster (requires a gated manifest with source=mongo)
python pipeline/segmentation/segment.py \
  --dataset registry/segmentation-features-v0.2.0.jsonl \
  --version v0.2.0
```

`check-ml-gates.ts` always emits `G5 = DESCONOCIDO`; that is intentional. The
aggregate still requires every required gate to be `PASA`, so the report must
carry a verified G5 attestation (manual after the checks, or from CI) before
feature generation. Removing G5 or relaxing the gate is not supported.

`--smoke` runs the whole pipeline on a fixture. It requires `--out` outside
`registry/` and always writes `conclusive: false`:

```bash
cd ml
python pipeline/segmentation/segment.py \
  --dataset /tmp/segmentation-ci.jsonl \
  --out /tmp/segmentation-ci.json \
  --smoke
```

The dataset needs a sibling `<stem>.manifest.json` with `sha256` and
`gatesPassed`/`source`. Tests:

```bash
cd ml
python -m unittest discover -s tests -v
```

### Data sufficiency and the local datasets

- The CI fixture is 180 rows: enough to exercise the method, not to conclude.
- The aggregate excludes `isSynthetic=true` and the F-04 gates measure only
  real appointments (`G1 >= 2000`). The 2,500 synthetic seed is mathematically
  sufficient for `K <= 8` (~312 rows/cluster) but is **not admissible**: it
  cannot make G1/G2/G3 pass or produce `conclusive: true`.
- With 2,000 real consented appointments and 46 dimensions, `K <= 8` gives
  ~250 rows/cluster, above the 50-row heuristic. If `emptyBands` is non-empty,
  collect more history or merge rare bands in a follow-up.
- **Already-local external data (not used by CI, never conclusive):**
  - `data/KaggleV2-May-2016.csv` (110,527 rows, CC BY-SA 4.0) can derive
    `weekday`, `leadTimeDays`, `priorCount` and `priorNoShowRate` per
    `PatientId`. It cannot derive `timeBand` (no slot hour) or
    `priorCancelRate` (no cancellation timestamp); `speciality` is absent and
    becomes `unknown`. See `data/README.md` for the exact mapping.
  - `data/synthea/` (~5k encounters, Apache-2.0, 100% synthetic) has no no-show
    label, so it cannot derive `priorCancelRate`/`priorNoShowRate`. It is useful
    for volume/shape only.
  - Both are external/synthetic: they never count toward F-04 and can never
    produce a `source=mongo` conclusive artifact. Do not copy them into
    `registry/`.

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