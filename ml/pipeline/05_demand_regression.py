"""Regresión de demanda semanal por especialidad. Track separado del no-show.

Lee el CSV del builder TS (`backend/src/ml-serving/dataset/build-demand-dataset.ts`),
hace split temporal por semana, compara LinearRegression/Ridge contra baselines
naive y escribe un reporte Markdown. No toca serving, artefactos ni el track de
no-show. Solo pandas/numpy/scikit-learn (sin dependencias nuevas).
"""
from __future__ import annotations

import argparse
import json
from pathlib import Path

import numpy as np
import pandas as pd
from sklearn.linear_model import LinearRegression, Ridge
from sklearn.metrics import mean_absolute_error, mean_squared_error, r2_score
from sklearn.pipeline import make_pipeline
from sklearn.preprocessing import StandardScaler

ROOT = Path(__file__).resolve().parents[1]
REGISTRY = ROOT / "registry"
DEFAULT_INPUT = REGISTRY / "demand-v0.1.0.csv"
DEFAULT_REPORT = ROOT / "reports" / "demand_regression_report.md"

TARGET = "y"
FEATURES = [
    "lag_1_week",
    "lag_2_week",
    "lag_4_week",
    "rolling_mean_4_week",
    "week_of_year",
    "month",
]
REQUIRED = ["week_start", "speciality_slug", TARGET]
LAG_COLUMNS = [
    "lag_1_week",
    "lag_2_week",
    "lag_4_week",
    "rolling_mean_4_week",
]
PHI_TERMS = (
    "userid",
    "patientid",
    "patientkey",
    "name",
    "email",
    "phone",
    "address",
    "dob",
    "gender",
    "notes",
    "freetext",
    "cancellationreason",
    "userdata",
    "docdata",
)


def assert_no_phi_columns(frame: pd.DataFrame) -> None:
    forbidden = [
        column
        for column in frame.columns
        if any(term in column.lower() for term in PHI_TERMS)
    ]
    if forbidden:
        raise ValueError(f"columnas prohibidas (posible PHI): {forbidden}")


def load_dataset(path: Path) -> pd.DataFrame:
    if not path.exists():
        raise FileNotFoundError(f"dataset no encontrado: {path}")
    frame = pd.read_csv(path)
    missing = [column for column in REQUIRED if column not in frame.columns]
    if missing:
        raise ValueError(f"faltan columnas obligatorias: {missing}")
    assert_no_phi_columns(frame)
    frame["week_start"] = pd.to_datetime(frame["week_start"], utc=True)
    frame["speciality_slug"] = frame["speciality_slug"].astype(str)
    frame[TARGET] = pd.to_numeric(frame[TARGET], errors="coerce")
    if frame[TARGET].isna().any():
        raise ValueError("y contiene valores no numéricos")
    frame = frame.sort_values(["speciality_slug", "week_start"]).reset_index(
        drop=True
    )
    duplicated = frame.duplicated(
        subset=["speciality_slug", "week_start"], keep=False
    )
    if duplicated.any():
        sample = (
            frame.loc[duplicated, ["speciality_slug", "week_start"]]
            .head(5)
            .to_dict("records")
        )
        raise ValueError(
            f"claves duplicadas (speciality_slug, week_start): {sample}"
        )
    return frame


def assert_weekly_rows(frame: pd.DataFrame) -> None:
    """Rechaza huecos: shift(1) solo es "semana anterior" si son consecutivas."""
    for speciality, group in frame.groupby("speciality_slug", sort=False):
        weeks = group["week_start"].drop_duplicates().sort_values()
        gaps = weeks.diff().dropna()
        bad = gaps[gaps != pd.Timedelta(weeks=1)]
        if bad.empty:
            continue
        previous = weeks.shift(1)
        examples = [
            (previous.loc[index].date(), weeks.loc[index].date())
            for index in bad.index[:5]
        ]
        raise ValueError(
            f"semanas no consecutivas en {speciality!r}: {examples}. "
            "Genera una rejilla semanal continua (sin huecos) por especialidad."
        )


def add_lag_features(frame: pd.DataFrame) -> pd.DataFrame:
    """Recalcula lags causales desde y. Útil para CSV externos sin columnas lag."""
    out = (
        frame.sort_values(["speciality_slug", "week_start"])
        .reset_index(drop=True)
        .copy()
    )
    assert_weekly_rows(out)
    grouped = out.groupby("speciality_slug", sort=False)[TARGET]
    out["lag_1_week"] = grouped.shift(1)
    out["lag_2_week"] = grouped.shift(2)
    lag_3 = grouped.shift(3)
    out["lag_4_week"] = grouped.shift(4)
    out["rolling_mean_4_week"] = (
        out["lag_1_week"] + out["lag_2_week"] + lag_3 + out["lag_4_week"]
    ) / 4
    return out


def ensure_lag_features(frame: pd.DataFrame) -> pd.DataFrame:
    if all(column in frame.columns for column in LAG_COLUMNS):
        return frame
    return add_lag_features(frame)


def add_calendar_features(frame: pd.DataFrame) -> pd.DataFrame:
    out = frame.copy()
    if "week_of_year" not in out.columns:
        out["week_of_year"] = out["week_start"].dt.isocalendar().week.astype(int)
    if "month" not in out.columns:
        out["month"] = out["week_start"].dt.month.astype(int)
    return out


def ensure_features(frame: pd.DataFrame) -> pd.DataFrame:
    return add_calendar_features(ensure_lag_features(frame))


def time_split(
    frame: pd.DataFrame, train_fraction: float = 0.8
) -> tuple[pd.DataFrame, pd.DataFrame, pd.Timestamp]:
    weeks = np.sort(frame["week_start"].unique())
    if len(weeks) < 2:
        raise ValueError(f"semanas insuficientes para split temporal: {len(weeks)}")
    if not 0 < train_fraction < 1:
        raise ValueError("train_fraction debe estar en (0, 1)")
    cutoff_index = max(1, int(len(weeks) * train_fraction))
    cutoff_index = min(cutoff_index, len(weeks) - 1)
    cutoff = pd.Timestamp(weeks[cutoff_index])
    train = frame[frame["week_start"] < cutoff].copy()
    test = frame[frame["week_start"] >= cutoff].copy()
    if train.empty or test.empty:
        raise ValueError("split temporal vacío; revisa el dataset")
    return train, test, cutoff


def complete_rows(frame: pd.DataFrame) -> pd.DataFrame:
    return frame.dropna(subset=FEATURES + [TARGET]).copy()


def prepare_features(
    train: pd.DataFrame, test: pd.DataFrame
) -> tuple[pd.DataFrame, pd.DataFrame, pd.DataFrame, pd.DataFrame]:
    train = complete_rows(train)
    test = complete_rows(test)
    if train.empty or test.empty:
        raise ValueError("sin filas completas tras eliminar lags incompletos")

    train_x = pd.get_dummies(
        train[FEATURES + ["speciality_slug"]],
        columns=["speciality_slug"],
        drop_first=False,
    )
    test_x = pd.get_dummies(
        test[FEATURES + ["speciality_slug"]],
        columns=["speciality_slug"],
        drop_first=False,
    )
    test_x = test_x.reindex(columns=train_x.columns, fill_value=0)
    return train_x.astype(float), test_x.astype(float), train, test


def metrics(y_true: pd.Series, y_pred: np.ndarray) -> dict[str, float]:
    mae = float(mean_absolute_error(y_true, y_pred))
    rmse = float(np.sqrt(mean_squared_error(y_true, y_pred)))
    r2 = float(r2_score(y_true, y_pred)) if len(y_true) >= 2 else float("nan")
    return {"mae": mae, "rmse": rmse, "r2": r2}


def evaluate(
    frame: pd.DataFrame, seed: int = 42, train_fraction: float = 0.8
) -> dict:
    frame = ensure_features(frame)
    train, test, cutoff = time_split(frame, train_fraction)
    train_x, test_x, train_complete, test_complete = prepare_features(
        train, test
    )

    predictions: dict[str, np.ndarray] = {}
    predictions["naive_last_value"] = test_complete["lag_1_week"].to_numpy(
        dtype=float
    )

    train_means = train_complete.groupby("speciality_slug")[TARGET].mean()
    global_mean = float(train_complete[TARGET].mean())
    predictions["naive_mean"] = (
        test_complete["speciality_slug"]
        .map(train_means)
        .fillna(global_mean)
        .to_numpy(dtype=float)
    )

    models = {
        "linear_regression": LinearRegression(),
        "ridge_alpha_1": make_pipeline(StandardScaler(), Ridge(alpha=1.0)),
    }
    train_y = train_complete[TARGET].astype(float)
    test_y = test_complete[TARGET].astype(float)
    for name, model in models.items():
        model.fit(train_x, train_y)
        predictions[name] = model.predict(test_x)

    results = {
        name: metrics(test_y, prediction)
        for name, prediction in predictions.items()
    }
    return {
        "rows": len(frame),
        "weeks": int(frame["week_start"].nunique()),
        "specialities": int(frame["speciality_slug"].nunique()),
        "train_rows": len(train_complete),
        "test_rows": len(test_complete),
        "train_start": train_complete["week_start"].min(),
        "train_end": train_complete["week_start"].max(),
        "test_start": test_complete["week_start"].min(),
        "test_end": test_complete["week_start"].max(),
        "cutoff": cutoff,
        "seed": seed,
        "results": results,
    }


def load_manifest(path: Path) -> dict:
    manifest_path = path.with_suffix(".manifest.json")
    if not manifest_path.exists():
        return {}
    try:
        return json.loads(manifest_path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        return {}


def format_report(result: dict, input_path: Path, manifest: dict) -> str:
    def fmt(value: float) -> str:
        return "n/a" if np.isnan(value) else f"{value:.4f}"

    consent = manifest.get("consentCoverage")
    consent_text = (
        f"{consent * 100:.2f}%"
        if isinstance(consent, (int, float))
        else "n/a"
    )

    lines = [
        "# Demand / Lead-Time Regression Report",
        "",
        "Track de regresión de **demanda semanal por especialidad**. "
        "**No** forma parte del clasificador de no-show.",
        "",
        "## Dataset",
        "",
        f"- Input: `{input_path}`",
        f"- Filas evaluadas: {result['rows']}",
        f"- Semanas: {result['weeks']}",
        f"- Especialidades: {result['specialities']}",
        f"- Train: {result['train_rows']} filas "
        f"({result['train_start'].date()} → {result['train_end'].date()})",
        f"- Test: {result['test_rows']} filas "
        f"({result['test_start'].date()} → {result['test_end'].date()})",
        f"- Corte temporal: {result['cutoff'].date()} (test empieza aquí)",
        f"- Seed: {result['seed']} (modelos deterministas; sin paso aleatorio)",
        "",
        "## Manifest",
        "",
        f"- Source: `{manifest.get('source', 'desconocido')}`",
        f"- sha256: `{manifest.get('sha256', 'n/a')}`",
        f"- Consent coverage: {consent_text}",
        f"- gitCommit: `{manifest.get('gitCommit') or 'n/a'}`",
        "",
        "## Features",
        "",
        "`lag_1_week`, `lag_2_week`, `lag_4_week`, `rolling_mean_4_week` "
        "(solo semanas anteriores), `week_of_year`, `month` y "
        "`speciality_slug` codificada one-hot.",
        "",
        "## Métricas",
        "",
        "| Modelo / baseline | MAE | RMSE | R2 |",
        "| --- | ---: | ---: | ---: |",
    ]
    for name, values in result["results"].items():
        lines.append(
            f"| {name} | {fmt(values['mae'])} | {fmt(values['rmse'])} | "
            f"{fmt(values['r2'])} |"
        )

    lines += [
        "",
        "## Limitaciones",
        "",
        "- Con ~2.500 citas en ~26 semanas, la serie semanal por especialidad "
        "puede quedar por debajo de 30 puntos y ser muy dispersa.",
        "- La agregación semanal es preferible a la diaria: menos sparse, "
        "series más estables.",
        "- `speciality_slug` one-hot evita asumir orden entre especialidades, "
        "pero con series cortas puede sobreajustar; Ridge lo mitiga.",
        "- Las features de calendario son lineales; no capturan estacionalidad "
        "compleja. Un modelo por especialidad o jerárquico queda fuera de "
        "alcance.",
        "- Si el dataset es sintético o externo, las métricas son de referencia "
        "y no evidencia de demanda real.",
        "",
        "## Datos externos",
        "",
        "Si la serie sigue siendo sparse, usar un dataset de demanda con más "
        "volumen:",
        "",
        "- Synthea: https://github.com/synthetichealth/synthea (generar una "
        "población mayor; el sample local `ml/data/synthea/` tiene ~5k "
        "encuentros).",
        "- NHS Open Data / OpenPrescribing: https://openprescribing.net/ "
        "(actividad asistencial agregada).",
        "- data.gov / Kaggle: buscar \"hospital appointments demand\" o "
        "\"outpatient appointments\".",
        "- Kaggle \"Medical Appointment No Shows\": solo como referencia de "
        "estructura; su target es no-show, no demanda.",
        "",
        "## Separación del no-show",
        "",
        "Este track **no** es parte del clasificador de no-show. No lee "
        "`dataset-v0.1.0.jsonl`, no escribe `model-*.json`, `metrics.json` ni "
        "`golden.json`, y no cambia serving.",
        "",
    ]

    if manifest.get("source") not in (None, "mongo"):
        lines.insert(
            -1,
            f"- `source={manifest.get('source')}`: métricas de referencia, "
            "no evidencia de demanda real.",
        )

    return "\n".join(lines)


def run_pipeline(
    input_path: Path,
    output_report: Path,
    seed: int = 42,
    train_fraction: float = 0.8,
) -> dict:
    frame = load_dataset(input_path)
    result = evaluate(frame, seed=seed, train_fraction=train_fraction)
    manifest = load_manifest(input_path)
    output_report.parent.mkdir(parents=True, exist_ok=True)
    output_report.write_text(
        format_report(result, input_path, manifest), encoding="utf-8"
    )
    return result


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--input", default=str(DEFAULT_INPUT))
    parser.add_argument("--output-report", default=str(DEFAULT_REPORT))
    parser.add_argument("--seed", type=int, default=42)
    parser.add_argument("--train-fraction", type=float, default=0.8)
    args = parser.parse_args()

    result = run_pipeline(
        Path(args.input),
        Path(args.output_report),
        seed=args.seed,
        train_fraction=args.train_fraction,
    )
    print(format_report(result, Path(args.input), load_manifest(Path(args.input))))
    print(f"Reporte escrito en {args.output_report}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())