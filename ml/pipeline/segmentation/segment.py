"""K-Means sobre (timeBand, weekday, leadTime, prior history, speciality).

No corre por defecto: el manifiesto de features debe declarar gatesPassed=true
y source=mongo. `--smoke` permite un fixture sintético solo para el unittest;
en ese modo el artefacto se marca conclusive=false y nunca toca registry/.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import sys
from datetime import datetime, timezone
from pathlib import Path

import numpy as np
import pandas as pd
from sklearn.cluster import AgglomerativeClustering, KMeans
from sklearn.metrics import adjusted_rand_score, silhouette_score

BANDS = ["morning", "afternoon", "evening", "night"]
LEAD_BANDS = [(0, 1), (2, 3), (4, 7), (8, 14), (15, 30), (31, 10**9)]
LEAD_LABELS = ["0-1d", "2-3d", "4-7d", "8-14d", "15-30d", "31d+"]
WEEKDAYS = ["sun", "mon", "tue", "wed", "thu", "fri", "sat"]
PRIOR_COUNT_BANDS = [(0, 0), (1, 1), (2, 3), (4, 7), (8, 15), (16, 10**9)]
PRIOR_COUNT_LABELS = ["0", "1", "2-3", "4-7", "8-15", "16+"]
# El primer tramo es exactamente 0; el resto son intervalos (low, high].
PRIOR_RATE_BANDS = [
    (0.0, 0.0),
    (0.0, 0.25),
    (0.25, 0.5),
    (0.5, 0.75),
    (0.75, 1.0),
]
PRIOR_RATE_LABELS = ["0", "1-25%", "26-50%", "51-75%", "76-100%"]
REQUIRED_COLUMNS = [
    "timeBand",
    "leadTimeDays",
    "weekday",
    "priorCount",
    "priorCancelRate",
    "priorNoShowRate",
    "speciality",
]
K_MIN, K_MAX = 2, 8
SEEDS = 30
TIE_EPS = 0.01
TOP_SPECIALITIES = 12
ML_ROOT = Path(__file__).resolve().parents[2]


def lead_band(days: int) -> int:
    for index, (low, high) in enumerate(LEAD_BANDS):
        if low <= days <= high:
            return index
    return len(LEAD_BANDS) - 1


def prior_count_band(count: int) -> int:
    value = max(0, int(count))
    for index, (low, high) in enumerate(PRIOR_COUNT_BANDS):
        if low <= value <= high:
            return index
    return len(PRIOR_COUNT_BANDS) - 1


def prior_rate_band(rate: float) -> int:
    value = min(1.0, max(0.0, float(rate)))
    if value == 0.0:
        return 0
    for index, (low, high) in enumerate(PRIOR_RATE_BANDS[1:], start=1):
        if low < value <= high:
            return index
    return len(PRIOR_RATE_BANDS) - 1


def load(dataset: Path) -> pd.DataFrame:
    frame = pd.read_json(dataset, lines=True)
    missing = [
        column for column in REQUIRED_COLUMNS if column not in frame.columns
    ]
    if missing:
        raise ValueError(f"faltan columnas: {', '.join(missing)}")
    frame["leadBand"] = frame["leadTimeDays"].fillna(0).astype(int).map(lead_band)
    frame["weekday"] = frame["weekday"].fillna(0).astype(int).clip(0, 6)
    frame["priorCount"] = frame["priorCount"].fillna(0).astype(int).clip(lower=0)
    frame["priorCancelRate"] = (
        frame["priorCancelRate"].fillna(0.0).astype(float).clip(0.0, 1.0)
    )
    frame["priorNoShowRate"] = (
        frame["priorNoShowRate"].fillna(0.0).astype(float).clip(0.0, 1.0)
    )
    frame["speciality"] = frame["speciality"].fillna("unknown").astype(str)
    frame["priorCountBand"] = frame["priorCount"].map(prior_count_band)
    frame["priorCancelBand"] = frame["priorCancelRate"].map(prior_rate_band)
    frame["priorNoShowBand"] = frame["priorNoShowRate"].map(prior_rate_band)
    return frame


def one_hot(values: np.ndarray, size: int) -> np.ndarray:
    block = np.zeros((len(values), size))
    for index in range(size):
        block[:, index] = (values == index).astype(float)
    return block


def encode(frame: pd.DataFrame) -> tuple[np.ndarray, dict]:
    """One-hot de bandas, weekday, historial binned y especialidad."""
    counts = frame["speciality"].value_counts()
    top = counts.head(TOP_SPECIALITIES).index.tolist()
    levels = list(dict.fromkeys(top + ["other"]))
    mapped = frame["speciality"].where(frame["speciality"].isin(top), "other")

    time_bands = frame["timeBand"].map(
        {label: index for index, label in enumerate(BANDS)}
    )
    specialities = mapped.map(
        {label: index for index, label in enumerate(levels)}
    )
    matrix = np.hstack(
        [
            one_hot(time_bands.fillna(-1).astype(int).to_numpy(), len(BANDS)),
            one_hot(frame["leadBand"].to_numpy(), len(LEAD_LABELS)),
            one_hot(frame["weekday"].to_numpy(), len(WEEKDAYS)),
            one_hot(
                frame["priorCountBand"].to_numpy(),
                len(PRIOR_COUNT_LABELS),
            ),
            one_hot(
                frame["priorCancelBand"].to_numpy(),
                len(PRIOR_RATE_LABELS),
            ),
            one_hot(
                frame["priorNoShowBand"].to_numpy(),
                len(PRIOR_RATE_LABELS),
            ),
            one_hot(
                specialities.fillna(-1).astype(int).to_numpy(),
                len(levels),
            ),
        ]
    )
    encoding = {
        "timeBands": BANDS,
        "leadBands": LEAD_LABELS,
        "weekdayBands": WEEKDAYS,
        "priorCountBands": PRIOR_COUNT_LABELS,
        "priorCancelBands": PRIOR_RATE_LABELS,
        "priorNoShowBands": PRIOR_RATE_LABELS,
        "specialities": levels[:-1],
        "otherBucket": "other",
    }
    return matrix, encoding


def choose_k(matrix: np.ndarray, seed: int) -> tuple[int, list[dict]]:
    """Barrido de silhouette; desempate: preferir k menor si diff < TIE_EPS."""
    n = len(matrix)
    sweep: list[dict] = []
    for k in range(K_MIN, min(K_MAX, n - 1) + 1):
        labels = KMeans(n_clusters=k, n_init=10, random_state=seed).fit_predict(matrix)
        sweep.append({"k": k, "silhouette": round(float(silhouette_score(matrix, labels)), 4)})
    if not sweep:
        raise ValueError(f"filas insuficientes para silhouette: {n}")
    chosen = sweep[0]
    for row in sweep[1:]:
        if row["silhouette"] > chosen["silhouette"] + TIE_EPS:
            chosen = row
    return chosen["k"], sweep


def stability(matrix: np.ndarray, k: int) -> dict:
    reference = KMeans(n_clusters=k, n_init=10, random_state=42).fit_predict(matrix)
    silhouettes, aris = [], []
    for seed in range(SEEDS):
        labels = KMeans(n_clusters=k, n_init=10, random_state=seed).fit_predict(matrix)
        silhouettes.append(silhouette_score(matrix, labels))
        aris.append(adjusted_rand_score(reference, labels))
    return {
        "seeds": SEEDS,
        "silhouetteMean": round(float(np.mean(silhouettes)), 4),
        "silhouetteStd": round(float(np.std(silhouettes)), 4),
        "ariMean": round(float(np.mean(aris)), 4),
        "ariStd": round(float(np.std(aris)), 4),
    }


def distribution(series: pd.Series, limit: int | None = None) -> dict:
    counts = series.value_counts(normalize=True)
    if limit:
        counts = counts.head(limit)
    return {str(key): round(float(value), 4) for key, value in counts.items()}


def band_counts(series: pd.Series, labels: list[str]) -> dict[str, int]:
    counts = series.value_counts()
    return {
        label: int(counts.get(index, 0))
        for index, label in enumerate(labels)
    }


def feature_coverage(frame: pd.DataFrame) -> dict:
    return {
        "weekday": band_counts(frame["weekday"], WEEKDAYS),
        "priorCount": band_counts(
            frame["priorCountBand"], PRIOR_COUNT_LABELS
        ),
        "priorCancelRate": band_counts(
            frame["priorCancelBand"], PRIOR_RATE_LABELS
        ),
        "priorNoShowRate": band_counts(
            frame["priorNoShowBand"], PRIOR_RATE_LABELS
        ),
    }


def empty_bands(coverage: dict) -> list[str]:
    return [
        f"{name}:{label}"
        for name, counts in coverage.items()
        for label, count in counts.items()
        if count == 0
    ]


def segments(frame: pd.DataFrame, labels: np.ndarray) -> list[dict]:
    total = len(frame)
    result = []
    for cluster in sorted(set(labels.tolist())):
        mask = labels == cluster
        sub = frame[mask]
        size = int(mask.sum())
        result.append(
            {
                "id": int(cluster),
                "size": size,
                "share": round(size / total, 4),
                "timeBand": distribution(sub["timeBand"]),
                "weekday": distribution(
                    sub["weekday"].map(lambda i: WEEKDAYS[int(i)])
                ),
                "leadBand": distribution(
                    sub["leadBand"].map(lambda i: LEAD_LABELS[int(i)])
                ),
                "priorCount": distribution(
                    sub["priorCountBand"].map(
                        lambda i: PRIOR_COUNT_LABELS[int(i)]
                    )
                ),
                "priorCancelRate": distribution(
                    sub["priorCancelBand"].map(
                        lambda i: PRIOR_RATE_LABELS[int(i)]
                    )
                ),
                "priorNoShowRate": distribution(
                    sub["priorNoShowBand"].map(
                        lambda i: PRIOR_RATE_LABELS[int(i)]
                    )
                ),
                "speciality": distribution(sub["speciality"], limit=5),
            }
        )
    return result


def candidate_name(segment: dict) -> str:
    weekday = max(segment["weekday"], key=segment["weekday"].get)
    band = max(segment["timeBand"], key=segment["timeBand"].get)
    lead = max(segment["leadBand"], key=segment["leadBand"].get)
    spec = max(segment["speciality"], key=segment["speciality"].get)
    prior = max(segment["priorCount"], key=segment["priorCount"].get)
    return f"{weekday} {band} {spec} ({lead} lead, {prior} prior)"


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument(
        "--dataset",
        default="registry/segmentation-features-v0.2.0.jsonl",
    )
    parser.add_argument("--version", default="v0.2.0")
    parser.add_argument("--out", default="")
    parser.add_argument("--seed", type=int, default=42)
    parser.add_argument("--smoke", action="store_true")
    args = parser.parse_args()

    # Valida la salida del smoke antes de leer datos o clusterizar.
    if args.smoke:
        if not args.out:
            print(
                "--smoke exige --out temporal para no tocar registry/",
                file=sys.stderr,
            )
            return 2
        out_path = Path(args.out).resolve()
        registry = (ML_ROOT / "registry").resolve()
        if out_path == registry or registry in out_path.parents:
            print(
                "--smoke no puede escribir dentro de registry/",
                file=sys.stderr,
            )
            return 2

    dataset = Path(args.dataset).resolve()
    manifest_path = dataset.with_name(f"{dataset.stem}.manifest.json")
    if not manifest_path.exists():
        print(f"falta el manifest: {manifest_path}", file=sys.stderr)
        return 2
    manifest = json.loads(manifest_path.read_text())
    digest = hashlib.sha256(dataset.read_bytes()).hexdigest()
    if manifest.get("sha256") != digest:
        print("sha256 no coincide", file=sys.stderr)
        return 2

    gated = (
        manifest.get("gatesPassed") is True
        and manifest.get("source") == "mongo"
    )
    if not gated and not args.smoke:
        print(
            "F-04 no PASA: manifiesto sin gatesPassed=true/source=mongo. "
            "Non-finding; no se clusteriza.",
            file=sys.stderr,
        )
        return 2

    try:
        frame = load(dataset)
    except ValueError as error:
        print(str(error), file=sys.stderr)
        return 2
    if len(frame) < 30:
        print(f"filas insuficientes: {len(frame)}", file=sys.stderr)
        return 2

    coverage = feature_coverage(frame)
    empty = empty_bands(coverage)
    if empty:
        print(f"aviso: bins vacíos: {', '.join(empty)}", file=sys.stderr)

    matrix, encoding = encode(frame)
    try:
        k, sweep = choose_k(matrix, args.seed)
    except ValueError as error:
        print(str(error), file=sys.stderr)
        return 2
    labels = KMeans(
        n_clusters=k, n_init=10, random_state=args.seed
    ).fit_predict(matrix)
    hier = AgglomerativeClustering(
        n_clusters=k, linkage="ward"
    ).fit_predict(matrix)

    result = {
        "version": args.version,
        "generatedAt": datetime.now(timezone.utc).isoformat(),
        "conclusive": bool(gated and not args.smoke),
        "source": manifest.get("source"),
        "nRows": int(len(frame)),
        "encoding": encoding,
        "featureCoverage": coverage,
        "emptyBands": empty,
        "kSweep": sweep,
        "chosenK": int(k),
        "stability": stability(matrix, k),
        "hierarchicalSanity": {
            "k": int(k),
            "ariVsKmeans": round(float(adjusted_rand_score(labels, hier)), 4),
            "note": "exploratorio; nunca elige k",
        },
        "segments": segments(frame, labels),
        "opsValidation": "pending",
    }
    result["candidateNames"] = [candidate_name(s) for s in result["segments"]]

    out = (
        Path(args.out).resolve()
        if args.out
        else Path("registry") / f"segmentation-{args.version}.json"
    )
    out.parent.mkdir(parents=True, exist_ok=True)
    text = json.dumps(result, indent=2) + "\n"
    out.write_text(text)
    (out.with_name(f"{out.stem}.manifest.json")).write_text(
        json.dumps(
            {
                "version": args.version,
                "sha256": hashlib.sha256(text.encode()).hexdigest(),
                "conclusive": result["conclusive"],
                "generatedAt": result["generatedAt"],
            },
            indent=2,
        )
        + "\n"
    )
    print(
        json.dumps(
            {"chosenK": k, "conclusive": result["conclusive"], "out": str(out)},
            indent=2,
        )
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
