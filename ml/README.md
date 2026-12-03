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