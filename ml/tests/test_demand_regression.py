"""Tests del track de demanda semanal. Sin Mongo, sin datos reales.

Se usa `unittest` (stdlib) para no añadir `pytest` a requirements. El archivo
es descubrible por pytest si el entorno lo tiene instalado.
"""
from __future__ import annotations

import importlib.util
import tempfile
import unittest
from pathlib import Path

import numpy as np
import pandas as pd

ML = Path(__file__).resolve().parents[1]
PIPELINE = ML / "pipeline" / "05_demand_regression.py"

spec = importlib.util.spec_from_file_location("demand_regression", PIPELINE)
assert spec and spec.loader
demand = importlib.util.module_from_spec(spec)
spec.loader.exec_module(demand)


def weekly_fixture(
    weeks: int = 12,
    specialities: tuple[str, ...] = ("cardiology", "dermatology"),
) -> pd.DataFrame:
    rows = []
    start = pd.Timestamp("2025-01-06")  # lunes
    for speciality_index, speciality in enumerate(specialities):
        for week in range(weeks):
            rows.append(
                {
                    "week_start": start + pd.Timedelta(weeks=week),
                    "speciality_slug": speciality,
                    "y": 10 + week + speciality_index * 3,
                }
            )
    return pd.DataFrame(rows)


class DemandRegressionTest(unittest.TestCase):
    def test_time_split_is_chronological(self) -> None:
        frame = demand.ensure_lag_features(weekly_fixture(weeks=10))
        train, test, cutoff = demand.time_split(frame, 0.8)
        self.assertFalse(train.empty)
        self.assertFalse(test.empty)
        self.assertLess(train["week_start"].max(), test["week_start"].min())
        self.assertEqual(test["week_start"].min(), cutoff)

    def test_lags_only_use_past(self) -> None:
        frame = pd.DataFrame(
            {
                "week_start": pd.date_range(
                    "2025-01-06", periods=6, freq="7D", tz="UTC"
                ),
                "speciality_slug": "cardiology",
                "y": [10, 20, 30, 40, 50, 60],
            }
        )
        with_lags = demand.add_lag_features(frame)
        self.assertTrue(np.isnan(with_lags.loc[0, "lag_1_week"]))
        self.assertEqual(with_lags.loc[1, "lag_1_week"], 10)
        self.assertEqual(with_lags.loc[5, "lag_1_week"], 50)
        self.assertEqual(with_lags.loc[4, "rolling_mean_4_week"], 25)
        self.assertEqual(with_lags.loc[5, "rolling_mean_4_week"], 35)
        # Ningún lag puede mirar la semana actual ni futura.
        self.assertTrue(
            (
                with_lags["lag_1_week"].iloc[1:].to_numpy()
                == with_lags["y"].iloc[:-1].to_numpy()
            ).all()
        )

    def test_duplicate_keys_rejected(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            dataset = Path(tmp) / "demand.csv"
            frame = weekly_fixture(weeks=6)
            duplicated = pd.concat(
                [frame, frame.iloc[[0]]], ignore_index=True
            )
            duplicated.to_csv(dataset, index=False)
            with self.assertRaises(ValueError):
                demand.load_dataset(dataset)

    def test_missing_week_rejected(self) -> None:
        frame = weekly_fixture(weeks=6)
        gap = (frame["speciality_slug"] == "cardiology") & (
            frame["week_start"] == pd.Timestamp("2025-01-20")
        )
        with self.assertRaises(ValueError):
            demand.add_lag_features(frame.loc[~gap].reset_index(drop=True))

    def test_metrics_computed(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            dataset = root / "demand.csv"
            report = root / "report.md"
            weekly_fixture(weeks=12).to_csv(dataset, index=False)
            result = demand.run_pipeline(dataset, report)
            text = report.read_text(encoding="utf-8")

        self.assertIn("MAE", text)
        self.assertIn("RMSE", text)
        self.assertIn("R2", text)
        self.assertIn("linear_regression", text)
        self.assertIn("ridge_alpha_1", text)
        self.assertIn("naive_last_value", text)
        self.assertIn("naive_mean", text)
        self.assertGreater(result["train_rows"], 0)
        self.assertGreater(result["test_rows"], 0)
        self.assertLess(result["train_end"], result["test_start"])

    def test_no_phi_columns(self) -> None:
        clean = pd.DataFrame(
            {"week_start": [], "speciality_slug": [], "y": []}
        )
        demand.assert_no_phi_columns(clean)
        with self.assertRaises(ValueError):
            demand.assert_no_phi_columns(
                pd.DataFrame({"week_start": [], "patientName": []})
            )


if __name__ == "__main__":
    unittest.main()