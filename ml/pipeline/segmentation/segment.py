"""K-Means sobre (timeBand, leadTime, speciality). Offline y gated.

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


def load(dataset: Path) -> pd.DataFrame:
    frame = pd.read_json(dataset, lines=True)
    frame["leadBand"] = frame["leadTimeDays"].fillna(0).astype(int).map(lead_band)
    frame["speciality"] = frame["speciality"].fillna("unknown").astype(str)
    return frame


def encode(frame: pd.DataFrame) -> tuple[np.ndarray, dict]:
    """One-hot de todo: bandas de tiempo, bandas de lead y especialidad."""
    counts = frame["speciality"].value_counts()
    top = counts.head(TOP_SPECIALITIES).index.tolist()
    levels = list(dict.fromkeys(top + ["other"]))
    mapped = frame["speciality"].where(frame["speciality"].isin(top), "other")

    matrix = np.zeros((len(frame), len(BANDS) + len(LEAD_LABELS) + len(levels)))
    bands = frame["timeBand"].to_numpy()
    leads = frame["leadBand"].to_numpy()
    specs = mapped.to_numpy()
    for i, band in enumerate(BANDS):
        matrix[:, i] = (bands == band).astype(float)
    offset = len(BANDS)
    for i in range(len(LEAD_LABELS)):
        matrix[:, offset + i] = (leads == i).astype(float)
    offset += len(LEAD_LABELS)
    for i, spec in enumerate(levels):
        matrix[:, offset + i] = (specs == spec).astype(float)

    encoding = {
        "timeBands": BANDS,
        "leadBands": LEAD_LABELS,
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
                "leadBand": distribution(
                    sub["leadBand"].map(lambda i: LEAD_LABELS[int(i)])
                ),
                "speciality": distribution(sub["speciality"], limit=5),
            }
        )
    return result


def candidate_name(segment: dict) -> str:
    band = max(segment["timeBand"], key=segment["timeBand"].get)
    lead = max(segment["leadBand"], key=segment["leadBand"].get)
    spec = max(segment["speciality"], key=segment["speciality"].get)
    return f"{band} {spec} ({lead} lead)"


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--dataset", default="registry/segmentation-features-v0.1.0.jsonl")
    parser.add_argument("--version", default="v0.1.0")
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
            print("--smoke no puede escribir dentro de registry/", file=sys.stderr)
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

    gated = manifest.get("gatesPassed") is True and manifest.get("source") == "mongo"
    if not gated and not args.smoke:
        print(
            "F-04 no PASA: manifiesto sin gatesPassed=true/source=mongo. "
            "Non-finding; no se clusteriza.",
            file=sys.stderr,
        )
        return 2

    frame = load(dataset)
    if len(frame) < 30:
        print(f"filas insuficientes: {len(frame)}", file=sys.stderr)
        return 2

    matrix, encoding = encode(frame)
    try:
        k, sweep = choose_k(matrix, args.seed)
    except ValueError as error:
        print(str(error), file=sys.stderr)
        return 2
    labels = KMeans(n_clusters=k, n_init=10, random_state=args.seed).fit_predict(matrix)
    hier = AgglomerativeClustering(n_clusters=k, linkage="ward").fit_predict(matrix)

    result = {
        "version": args.version,
        "generatedAt": datetime.now(timezone.utc).isoformat(),
        "conclusive": bool(gated and not args.smoke),
        "source": manifest.get("source"),
        "nRows": int(len(frame)),
        "encoding": encoding,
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

    out = Path(args.out).resolve() if args.out else Path("registry") / f"segmentation-{args.version}.json"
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
    print(json.dumps({"chosenK": k, "conclusive": result["conclusive"], "out": str(out)}, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
