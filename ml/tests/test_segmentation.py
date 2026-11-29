"""Smoke del pipeline de segmentación sobre fixture sintético.

No toca registry/ ni datos reales. El fixture declara gatesPassed=false, así que
el artefacto resultante es conclusive=false (solo verifica que el método corre).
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


def write_fixture(root: Path) -> Path:
    rng = random.Random(11)
    rows = []
    for index in range(180):
        rows.append(
            {
                "timeBand": BANDS[index % len(BANDS)],
                "leadTimeDays": rng.choice([0, 1, 2, 5, 9, 20, 40]),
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
                "source": "fixture",
                "gatesPassed": False,
                "sha256": hashlib.sha256(dataset.read_bytes()).hexdigest(),
                "nRows": len(rows),
            }
        ),
        encoding="utf-8",
    )
    return dataset


class SegmentationTest(unittest.TestCase):
    def test_smoke_runs_and_is_non_conclusive(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            dataset = write_fixture(root)
            out = root / "segmentation-ci.json"
            result = subprocess.run(
                [
                    sys.executable,
                    str(SCRIPT),
                    "--dataset",
                    str(dataset),
                    "--out",
                    str(out),
                    "--smoke",
                    "--version",
                    "ci",
                ],
                capture_output=True,
                text=True,
            )
            self.assertEqual(result.returncode, 0, result.stderr)
            artifact = json.loads(out.read_text())
            self.assertFalse(artifact["conclusive"])
            self.assertGreaterEqual(artifact["chosenK"], 2)
            self.assertIn("stability", artifact)
            self.assertTrue(all("share" in s for s in artifact["segments"]))
            text = out.read_text()
            self.assertNotIn("patientKey", text)
            self.assertNotIn("appointmentId", text)

    def test_gate_blocks_without_smoke(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            dataset = write_fixture(root)
            result = subprocess.run(
                [
                    sys.executable,
                    str(SCRIPT),
                    "--dataset",
                    str(dataset),
                    "--out",
                    str(root / "x.json"),
                    "--version",
                    "ci",
                ],
                capture_output=True,
                text=True,
            )
            self.assertEqual(result.returncode, 2)
            self.assertFalse((root / "x.json").exists())


if __name__ == "__main__":
    unittest.main()
