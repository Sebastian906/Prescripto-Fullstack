"""Smoke del pipeline de segmentación sobre fixture sintético.

No toca registry/ ni datos reales. El fixture puede declararse gated para
probar que --smoke siempre marca conclusive=false aunque el manifest diga
gatesPassed=true/source=mongo.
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
SCRIPT = ML / "pipeline" / "segmentation" / "segment.py"
BANDS = ["morning", "afternoon", "evening", "night"]
SPECIALITIES = ["cardiology", "dermatology", "surgery", "pediatrics"]
WEEKDAYS = list(range(7))
PRIOR_COUNTS = [0, 1, 2, 3, 5, 8, 16]
PRIOR_CANCEL_RATES = [0.0, 0.1, 0.25, 0.4, 0.6, 0.8, 1.0]
PRIOR_NOSHOW_RATES = [0.0, 0.15, 0.4, 0.6, 0.8, 1.0]


def write_fixture(
    root: Path,
    *,
    source: str = "fixture",
    gates_passed: bool = False,
) -> Path:
    rng = random.Random(11)
    rows = []
    for index in range(180):
        rows.append(
            {
                "timeBand": BANDS[index % len(BANDS)],
                "weekday": WEEKDAYS[index % len(WEEKDAYS)],
                "leadTimeDays": rng.choice([0, 1, 2, 5, 9, 20, 40]),
                "priorCount": PRIOR_COUNTS[index % len(PRIOR_COUNTS)],
                "priorCancelRate": PRIOR_CANCEL_RATES[
                    index % len(PRIOR_CANCEL_RATES)
                ],
                "priorNoShowRate": PRIOR_NOSHOW_RATES[
                    index % len(PRIOR_NOSHOW_RATES)
                ],
                "speciality": SPECIALITIES[index % len(SPECIALITIES)],
            }
        )
    dataset = root / "segmentation-ci.jsonl"
    dataset.write_text(
        "".join(json.dumps(row) + "\n" for row in rows), encoding="utf-8"
    )
    (root / f"{dataset.stem}.manifest.json").write_text(
        json.dumps(
            {
                "source": source,
                "gatesPassed": gates_passed,
                "sha256": hashlib.sha256(dataset.read_bytes()).hexdigest(),
                "nRows": len(rows),
            }
        ),
        encoding="utf-8",
    )
    return dataset


def run_segment(
    dataset: Path, out: Path, *extra: str
) -> subprocess.CompletedProcess:
    return subprocess.run(
        [
            sys.executable,
            str(SCRIPT),
            "--dataset",
            str(dataset),
            "--out",
            str(out),
            "--version",
            "ci",
            *extra,
        ],
        capture_output=True,
        text=True,
    )


class SegmentationTest(unittest.TestCase):
    def test_smoke_runs_and_is_non_conclusive(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            dataset = write_fixture(root, source="mongo", gates_passed=True)
            out = root / "segmentation-ci.json"
            result = run_segment(dataset, out, "--smoke")
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertTrue(out.exists())
            artifact = json.loads(out.read_text())
            self.assertFalse(artifact["conclusive"])
            self.assertGreaterEqual(artifact["chosenK"], 2)
            self.assertIn("stability", artifact)
            self.assertTrue(all("share" in s for s in artifact["segments"]))
            self.assertEqual(artifact["emptyBands"], [])
            for segment in artifact["segments"]:
                self.assertIn("weekday", segment)
                self.assertIn("priorCount", segment)
                self.assertIn("priorCancelRate", segment)
                self.assertIn("priorNoShowRate", segment)
            self.assertEqual(
                len(artifact["candidateNames"]),
                len(artifact["segments"]),
            )
            text = out.read_text()
            for forbidden in ("label", "patientKey", "appointmentId"):
                self.assertNotIn(forbidden, text)

    def test_gate_blocks_without_smoke(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            dataset = write_fixture(root)
            result = run_segment(dataset, root / "x.json")
            self.assertEqual(result.returncode, 2)
            self.assertFalse((root / "x.json").exists())

    def test_gate_passes_with_mongo_manifest(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            dataset = write_fixture(root, source="mongo", gates_passed=True)
            out = root / "ok.json"
            result = run_segment(dataset, out)
            self.assertEqual(result.returncode, 0, result.stderr)
            artifact = json.loads(out.read_text())
            self.assertTrue(artifact["conclusive"])
            self.assertGreaterEqual(artifact["chosenK"], 2)

    def test_smoke_rejects_registry_output(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            dataset = write_fixture(root)
            out = ML / "registry" / "must-not-exist.json"
            result = run_segment(dataset, out, "--smoke")
            self.assertEqual(result.returncode, 2)
            self.assertFalse(out.exists())

if __name__ == "__main__":
    unittest.main()
