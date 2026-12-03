"""Benchmark académico de clasificadores sobre el dataset de no-show. No despliega.

Reutiliza `design_matrix`, `group_masks`, `scores` y `youden_threshold` de
`02_train.py` cargándolo por ruta: el nombre empieza por dígito y no es
importable. Mismo dataset/manifest, mismo split paciente-nivel 70/15/15 y mismo
seed que el baseline. Entrena con train, elige el umbral en validation y toca
el holdout una sola vez.

Nunca exporta modelo ni toca `model-*.json`, `metrics.json`, `golden.json` ni
`score.ts`. Siempre escribe el reporte; `conclusive` solo es true sin `--smoke`,
con source=mongo, >= 2000 filas, consent>=0.95 y una salida de
`pnpm ml:gates --json` con `blocked: false` (vía `--gates`).
"""
from __future__ import annotations

import argparse
import hashlib
import importlib.util
import json
import platform
import random
import sys
import time
from datetime import datetime, timezone
from importlib.metadata import PackageNotFoundError, version
from pathlib import Path

import numpy as np
import pandas as pd
from sklearn.dummy import DummyClassifier
from sklearn.ensemble import HistGradientBoostingClassifier, RandomForestClassifier
from sklearn.linear_model import LogisticRegression
from sklearn.metrics import average_precision_score, brier_score_loss, roc_auc_score
from sklearn.model_selection import StratifiedGroupKFold
from sklearn.naive_bayes import GaussianNB
from sklearn.neighbors import KNeighborsClassifier
from sklearn.pipeline import Pipeline
from sklearn.preprocessing import StandardScaler
from sklearn.svm import SVC
from sklearn.tree import DecisionTreeClassifier
from sklearn.calibration import CalibratedClassifierCV

ML_ROOT = Path(__file__).resolve().parents[1]
REGISTRY = ML_ROOT / "registry"
N_BOOT = 1000
DELTA_AUC_MIN = 0.03
BRIER_TOLERANCE = 0.02
CV_FOLDS = 5
MIN_APPOINTMENTS = 2000


def load_train():
    """`02_train.py` empieza por dígito: se carga por ruta, igual que 03_export."""
    path = Path(__file__).resolve().parent / "02_train.py"
    spec = importlib.util.spec_from_file_location("train_pipeline", path)
    module = importlib.util.module_from_spec(spec)
    assert spec.loader is not None
    spec.loader.exec_module(module)
    return module


TRAIN = load_train()


def factories(seed: int) -> dict[str, tuple]:
    """name -> (factory, classWeight, calibration). `n_jobs=1`: determinismo."""

    def scaled(estimator):
        return Pipeline([("scaler", StandardScaler()), ("clf", estimator)])

    return {
        "logistic": (
            lambda: scaled(
                LogisticRegression(
                    max_iter=1000, C=1.0, solver="lbfgs", class_weight="balanced"
                )
            ),
            "balanced",
            "sigmoid nativa del modelo",
        ),
        "knn": (
            lambda: scaled(
                KNeighborsClassifier(n_neighbors=15, weights="distance", n_jobs=1)
            ),
            None,
            "frecuencias sin calibrar; Brier como diagnóstico",
        ),
        "svm": (
            lambda: scaled(
                CalibratedClassifierCV(
                    SVC(
                        kernel="rbf",
                        class_weight="balanced",
                        random_state=seed,
                    ),
                    method="sigmoid",
                    ensemble=False,
                )
            ),
            "balanced",
            "Platt: CalibratedClassifierCV(sigmoid, ensemble=False)",
        ),
        "decision_tree": (
            lambda: DecisionTreeClassifier(
                max_depth=5,
                min_samples_leaf=10,
                class_weight="balanced",
                random_state=seed,
            ),
            "balanced",
            "frecuencias en hoja, sin calibrar",
        ),
        "random_forest": (
            lambda: RandomForestClassifier(
                n_estimators=200,
                max_depth=5,
                min_samples_leaf=10,
                class_weight="balanced",
                random_state=seed,
                n_jobs=1,
            ),
            "balanced",
            "voto medio, sin calibrar",
        ),
        "hist_gradient_boosting": (
            lambda: HistGradientBoostingClassifier(
                max_iter=200,
                learning_rate=0.1,
                max_depth=3,
                class_weight="balanced",
                random_state=seed,
            ),
            "balanced",
            "log-loss nativa",
        ),
        "gaussian_nb": (
            lambda: GaussianNB(),
            None,
            "probabilidad nativa de NB; sin calibrar",
        ),
        "dummy": (
            lambda: DummyClassifier(strategy="prior", random_state=seed),
            None,
            "prior constante (referencia: AUC 0.5)",
        ),
    }


def extended_scores(y_true, proba: np.ndarray, threshold: float) -> dict:
    metrics = TRAIN.scores(y_true, proba, threshold)
    metrics["prAuc"] = round(float(average_precision_score(y_true, proba)), 4)
    metrics["brier"] = round(float(brier_score_loss(y_true, proba)), 4)
    return metrics


def weighted_auc(y_true, scores, weights) -> float:
    """AUC Mann-Whitney con pesos y empates. Idéntico a roc_auc_score(sample_weight=)."""
    order = np.argsort(scores, kind="mergesort")
    ordered_scores = scores[order]
    ordered_y = y_true[order].astype(float)
    ordered_w = weights[order].astype(float)
    boundaries = np.flatnonzero(np.diff(ordered_scores)) + 1
    starts = np.r_[0, boundaries]
    positives = np.add.reduceat(ordered_w * ordered_y, starts)
    negatives = np.add.reduceat(ordered_w * (1.0 - ordered_y), starts)
    cumulative_negatives = np.r_[0.0, np.cumsum(negatives)[:-1]]
    total_positives = positives.sum()
    total_negatives = negatives.sum()
    if total_positives <= 0 or total_negatives <= 0:
        return float("nan")
    return float(
        (positives * (cumulative_negatives + 0.5 * negatives)).sum()
        / (total_positives * total_negatives)
    )


def bootstrap_ci(
    y_true, proba_base, proba_model, groups, rng, n_boot: int = N_BOOT
) -> dict | None:
    """CI95 de la diferencia de AUC remuestreando pacientes, no filas.

    Cada paciente elegido k veces pesa k: equivalente a duplicar sus filas y
    ~25× más rápido que llamar roc_auc_score por remuestreo.
    """
    keys = np.asarray(groups).astype(str)
    unique, inverse = np.unique(keys, return_inverse=True)
    y = np.asarray(y_true)
    deltas = []
    for _ in range(n_boot):
        counts = np.bincount(
            rng.integers(0, len(unique), size=len(unique)), minlength=len(unique)
        )
        weights = counts[inverse].astype(float)
        model_auc = weighted_auc(y, proba_model, weights)
        base_auc = weighted_auc(y, proba_base, weights)
        if np.isnan(model_auc) or np.isnan(base_auc):
            continue
        deltas.append(model_auc - base_auc)
    if not deltas:
        return None
    return {
        "ci_low": round(float(np.percentile(deltas, 2.5)), 4),
        "ci_high": round(float(np.percentile(deltas, 97.5)), 4),
        "p_value_aprox": round(float(np.mean(np.asarray(deltas) <= 0.0)), 4),
        "validResamples": len(deltas),
    }


def split_digest(frame: pd.DataFrame, masks: dict[str, pd.Series], seed: int) -> str:
    """Hash del split: seed + (patientKey -> splitName). Un cambio de asignación cambia."""
    assignments: dict[str, str] = {}
    for split, mask in masks.items():
        for key in frame.loc[mask, "patientKey"].astype(str):
            assignments[key] = split
    payload = json.dumps(
        {"seed": seed, "assignments": sorted(assignments.items())}, sort_keys=True
    )
    return hashlib.sha256(payload.encode()).hexdigest()


def load_gate_report(path: str) -> dict | None:
    """Lee la salida de `pnpm ml:gates --json`; sin archivo no hay evidencia."""
    if not path:
        return None
    try:
        report = json.loads(Path(path).read_text())
    except (OSError, ValueError):
        return None
    return report if isinstance(report, dict) else None


def library_versions() -> dict:
    versions = {"python": platform.python_version()}
    for package in ("scikit-learn", "numpy", "pandas"):
        try:
            versions[package] = version(package)
        except PackageNotFoundError:
            versions[package] = "unknown"
    return versions


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--dataset", default=str(REGISTRY / "dataset-v0.1.0.jsonl"))
    parser.add_argument("--version", default="v0.1.0")
    parser.add_argument("--seed", type=int, default=42)
    parser.add_argument("--out", default="")
    parser.add_argument("--gates", default="", help="salida JSON de pnpm ml:gates --json")
    parser.add_argument("--smoke", action="store_true")
    args = parser.parse_args()

    random.seed(args.seed)
    np.random.seed(args.seed)

    # El smoke nunca puede pisar el registry versionado.
    if args.smoke:
        if not args.out:
            print("--smoke exige --out temporal para no tocar registry/", file=sys.stderr)
            return 2
        out = Path(args.out).resolve()
        if out == REGISTRY or REGISTRY in out.parents:
            print("--smoke no puede escribir dentro de registry/", file=sys.stderr)
            return 2
    else:
        out = Path(args.out).resolve() if args.out else REGISTRY / f"benchmark-{args.version}.json"

    dataset = Path(args.dataset).resolve()
    manifest_path = dataset.with_name(f"{dataset.stem}.manifest.json")
    if not manifest_path.exists():
        print(f"falta el manifest: {manifest_path}", file=sys.stderr)
        return 2
    manifest = json.loads(manifest_path.read_text())
    digest = hashlib.sha256(dataset.read_bytes()).hexdigest()
    if manifest.get("sha256") != digest:
        print(f"sha256 no coincide: {digest} != {manifest.get('sha256')}", file=sys.stderr)
        return 2

    consent = manifest.get("consentCoverage")
    consent_ok = (
        isinstance(consent, (int, float)) and consent >= TRAIN.MIN_CONSENT_COVERAGE
    )
    volume_ok = int(manifest.get("nRows") or 0) >= MIN_APPOINTMENTS
    gate_report = load_gate_report(args.gates)
    gates_ok = gate_report is not None and gate_report.get("blocked") is False
    gates_green = (
        manifest.get("source") == "mongo" and volume_ok and consent_ok and gates_ok
    )
    if not gates_green and not args.smoke:
        reasons = []
        if manifest.get("source") != "mongo":
            reasons.append(f"source={manifest.get('source')}")
        if not volume_ok:
            reasons.append(f"nRows={manifest.get('nRows')} < {MIN_APPOINTMENTS}")
        if not consent_ok:
            reasons.append(f"consent={consent}")
        if not gates_ok:
            reasons.append("sin evidencia de ml:gates (--gates)")
        print(f"conclusive=false: {'; '.join(reasons)}", file=sys.stderr)

    frame = pd.read_json(dataset, lines=True)
    if len(frame) < TRAIN.MIN_ROWS:
        print(f"dataset demasiado pequeño: {len(frame)} < {TRAIN.MIN_ROWS}", file=sys.stderr)
        return 2

    labels = frame["label"].astype(int).to_numpy()
    groups = frame["patientKey"].to_numpy()
    matrix = TRAIN.design_matrix(frame)
    try:
        masks = TRAIN.group_masks(frame, args.seed)
    except ValueError as error:
        print(str(error), file=sys.stderr)
        return 2

    train_mask = masks["train"].to_numpy()
    val_mask = masks["validation"].to_numpy()
    hold_mask = masks["holdout"].to_numpy()
    fit_mask = train_mask | val_mask
    for split, mask in (
        ("train", train_mask),
        ("validation", val_mask),
        ("holdout", hold_mask),
    ):
        if int(mask.sum()) == 0 or len(np.unique(labels[mask])) < 2:
            print(f"split {split} insuficiente para AUC", file=sys.stderr)
            return 2

    matrix_train, labels_train = matrix[train_mask], labels[train_mask]
    matrix_fit, labels_fit, groups_fit = matrix[fit_mask], labels[fit_mask], groups[fit_mask]
    matrix_val, labels_val = matrix[val_mask], labels[val_mask]
    matrix_hold, labels_hold, groups_hold = matrix[hold_mask], labels[hold_mask], groups[hold_mask]

    catalog = factories(args.seed)
    models: dict[str, dict] = {}
    proba_hold: dict[str, np.ndarray] = {}

    for name, (factory, class_weight, calibration) in catalog.items():
        started = time.perf_counter()
        model = factory().fit(matrix_train, labels_train)
        fit_seconds = time.perf_counter() - started

        # Umbral solo en validation; holdout se toca una vez.
        threshold = TRAIN.youden_threshold(
            labels_val, model.predict_proba(matrix_val)[:, 1]
        )

        started = time.perf_counter()
        hold_proba = model.predict_proba(matrix_hold)[:, 1]
        predict_seconds = time.perf_counter() - started

        proba_hold[name] = hold_proba
        models[name] = {
            "classWeight": class_weight,
            "calibration": calibration,
            "holdout": extended_scores(labels_hold, hold_proba, threshold),
            "timing": {
                "fitSeconds": round(fit_seconds, 4),
                "predictSeconds": round(predict_seconds, 4),
            },
        }
        print(f"fit {name}: {len(matrix_train)} filas")

    cv = StratifiedGroupKFold(n_splits=CV_FOLDS, shuffle=True, random_state=args.seed)
    for name, (factory, _, _) in catalog.items():
        aucs = []
        for train_index, test_index in cv.split(matrix_fit, labels_fit, groups_fit):
            fold_labels = labels_fit[test_index]
            if len(np.unique(fold_labels)) < 2:
                continue
            estimator = factory().fit(matrix_fit[train_index], labels_fit[train_index])
            aucs.append(
                float(
                    roc_auc_score(
                        fold_labels,
                        estimator.predict_proba(matrix_fit[test_index])[:, 1],
                    )
                )
            )
        models[name]["cv"] = {
            "folds": CV_FOLDS,
            "foldsUsed": len(aucs),
            "aucMean": round(float(np.mean(aucs)), 4) if aucs else None,
            "aucStd": round(float(np.std(aucs)), 4) if aucs else None,
            "aucByFold": [round(value, 4) for value in aucs],
        }
        print(f"cv {name}: {len(aucs)} folds")

    baseline_auc = models["logistic"]["holdout"]["auc"]
    baseline_brier = models["logistic"]["holdout"]["brier"]
    models["logistic"]["delta_auc"] = 0.0
    models["logistic"]["bootstrap_vs_logistic"] = None
    models["logistic"]["calibration_ok"] = True

    rng = np.random.default_rng(args.seed)
    challenger = None
    for name, proba in proba_hold.items():
        if name == "logistic":
            continue
        models[name]["delta_auc"] = round(float(models[name]["holdout"]["auc"] - baseline_auc), 4)
        models[name]["bootstrap_vs_logistic"] = bootstrap_ci(
            labels_hold, proba_hold["logistic"], proba, groups_hold, rng
        )
        models[name]["calibration_ok"] = bool(
            models[name]["holdout"]["brier"] <= baseline_brier + BRIER_TOLERANCE
        )
        ci = models[name]["bootstrap_vs_logistic"]
        qualifies = (
            models[name]["delta_auc"] >= DELTA_AUC_MIN
            and ci is not None
            and ci["ci_low"] > 0
            and models[name]["calibration_ok"]
        )
        if qualifies and (
            challenger is None
            or models[name]["delta_auc"] > models[challenger]["delta_auc"]
        ):
            challenger = name

    best = models[challenger] if challenger else None
    decision = {
        "keep_logistic": challenger is None,
        "challenger": challenger,
        "delta_auc": 0.0 if best is None else best["delta_auc"],
        "ci_low": 0.0 if best is None else best["bootstrap_vs_logistic"]["ci_low"],
        "ci_high": 0.0 if best is None else best["bootstrap_vs_logistic"]["ci_high"],
        "calibration_ok": True if best is None else best["calibration_ok"],
        "rule": (
            f"challenger gana si delta_auc >= {DELTA_AUC_MIN}, CI95 excluye 0 "
            f"y Brier <= logistic + {BRIER_TOLERANCE}"
        ),
    }

    report = {
        "benchmark": args.version,
        "generatedAt": datetime.now(timezone.utc).isoformat(),
        "conclusive": bool(gates_green and not args.smoke),
        "dataset": {
            "version": manifest.get("version"),
            "sha256": digest,
            "nRows": int(len(frame)),
            "labelRate": round(float(labels.mean()), 4),
            "source": manifest.get("source"),
            "includeSynthetic": manifest.get("includeSynthetic"),
            "consentCoverage": consent,
            "gatesGreen": bool(gates_green),
            "volumeOk": bool(volume_ok),
            "gateReport": (
                None
                if gate_report is None
                else {"blocked": bool(gate_report.get("blocked"))}
            ),
        },
        "split": {
            "seed": args.seed,
            "patientLevel": True,
            "train": int(train_mask.sum()),
            "validation": int(val_mask.sum()),
            "holdout": int(hold_mask.sum()),
            "sha256": split_digest(frame, masks, args.seed),
        },
        "features": {
            "count": len(TRAIN.FEATURE_ORDER),
            "order": list(TRAIN.FEATURE_ORDER),
        },
        "crossValidation": {
            "strategy": "StratifiedGroupKFold",
            "folds": CV_FOLDS,
            "groups": "patient",
        },
        "models": models,
        "versions": library_versions(),
        "decision": decision,
        "limitations": [
            f"~{len(frame)} filas: muestra pequeña, intervalos amplios.",
            f"desbalance de clases (labelRate={round(float(labels.mean()), 4)}); class_weight='balanced' donde aplica.",
            f"{len(catalog) - 1} comparaciones contra logistic sin corrección por comparaciones múltiples; el umbral delta_auc={DELTA_AUC_MIN} y el CI bootstrap son la salvaguarda.",
            "split paciente-nivel 70/15/15: un paciente nunca cruza lados, pero reduce filas efectivas.",
            "modelo entrenado solo con train; threshold Youden en validation y aplicado una sola vez al holdout.",
            "bootstrap CI95 por paciente (n_boot=1000) sobre el holdout; remuestrea pacientes, no filas.",
            "KNN y GaussianNB sin calibración post-hoc; Brier es el diagnóstico.",
            "ningún modelo se exporta; el serving sigue usando logistic.",
            "conclusive=false mientras source!=mongo, nRows<2000, consent<0.95 o falte la salida de ml:gates: el dataset sintético no puede sostener la decisión.",
        ],
    }

    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(json.dumps(report, indent=2) + "\n")
    print(
        json.dumps(
            {"out": str(out), "conclusive": report["conclusive"], "decision": decision},
            indent=2,
        )
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
