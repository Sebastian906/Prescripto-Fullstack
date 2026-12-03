"""Smoke del benchmark: fixture sintético -> 04_benchmark.py -> JSON.

No toca registry/: el modo --smoke exige --out temporal.
"""
import hashlib
import json
import random
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

ML = Path(__file__).resolve().parents[1]
SCRIPT = ML / "pipeline" / "04_benchmark.py"
BANDS = ["morning", "afternoon", "evening", "night"]
PATIENTS = 80
PER_PATIENT = 6
MODELS = {
    "logistic",
    "knn",
    "svm",
    "decision_tree",
    "random_forest",
    "hist_gradient_boosting",
    "gaussian_nb",
    "dummy",
}


def write_fixture(root: Path, source: str = "fixture", consent: float = 1.0) -> Path:
    rng = random.Random(7)
    rows = []
    for index in range(PATIENTS * PER_PATIENT):
        lead = rng.randrange(0, 15)
        label = int(lead >= 5)
        if rng.random() < 0.1:  # ruido para que no sea separable trivialmente
            label = 1 - label
        rows.append(
            {
                "timeBand": BANDS[index % len(BANDS)],
                "weekday": index % 7,
                "leadTimeDays": lead,
                "priorCount": index % 6,
                "priorCancelRate": round((index % 5) / 10, 2),
                "priorNoShowRate": round((index % 3) / 10, 2),
                "label": label,
                "patientKey": f"p{index // PER_PATIENT:03d}",
            }
        )
    dataset = root / "dataset-ci.jsonl"
    dataset.write_text("".join(json.dumps(row) + "\n" for row in rows), encoding="utf-8")
    (root / f"{dataset.stem}.manifest.json").write_text(
        json.dumps(
            {
                "source": source,
                "version": "ci",
                "sha256": hashlib.sha256(dataset.read_bytes()).hexdigest(),
                "nRows": len(rows),
                "consentCoverage": consent,
            }
        ),
        encoding="utf-8",
    )
    return dataset


class BenchmarkTest(unittest.TestCase):
    def run_benchmark(self, root: Path, mode: str, source: str = "fixture") -> subprocess.CompletedProcess:
        dataset = write_fixture(root, source=source)
        return subprocess.run(
            [
                sys.executable,
                str(SCRIPT),
                "--dataset",
                str(dataset),
                "--out",
                str(root / "benchmark-ci.json"),
                "--version",
                "ci",
                *(["--smoke"] if mode == "smoke" else []),
            ],
            capture_output=True,
            text=True,
        )

    def test_smoke_writes_complete_report(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            result = self.run_benchmark(root, "smoke")
            self.assertEqual(result.returncode, 0, result.stderr)
            out = root / "benchmark-ci.json"
            text = out.read_text(encoding="utf-8")
            report = json.loads(text)

            self.assertFalse(report["conclusive"])
            self.assertEqual(set(report["models"]), MODELS)
            for model in report["models"].values():
                for key in ("auc", "prAuc", "brier", "precision", "recall", "f1", "confusion"):
                    self.assertIn(key, model["holdout"])
                self.assertIn("aucMean", model["cv"])
                self.assertIn("fitSeconds", model["timing"])

            self.assertEqual(
                report["dataset"]["sha256"],
                hashlib.sha256((root / "dataset-ci.jsonl").read_bytes()).hexdigest(),
            )
            self.assertEqual(
                report["split"]["train"]
                + report["split"]["validation"]
                + report["split"]["holdout"],
                report["dataset"]["nRows"],
            )
            self.assertIn("keep_logistic", report["decision"])
            # Sin PHI: ni identificadores de paciente ni texto libre.
            self.assertNotIn("patientKey", text)

    def test_synthetic_source_writes_report_but_is_not_conclusive(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            result = self.run_benchmark(root, "run", source="synthetic")
            self.assertEqual(result.returncode, 0, result.stderr)
            report = json.loads((root / "benchmark-ci.json").read_text(encoding="utf-8"))
            self.assertFalse(report["conclusive"])
            self.assertFalse(report["dataset"]["gatesGreen"])
            self.assertEqual(report["dataset"]["source"], "synthetic")


if __name__ == "__main__":
    unittest.main()
