# Clinician sign-off template — urgency bands

Status: **NOT SIGNED** (placeholder; do not fabricate a signature).

- Reviewer name: `<clinician name>`
- License / credential ID: `<license>`
- Role / specialty: `<role>`
- Date (UTC, ISO-8601): `<YYYY-MM-DD>`
- Dataset version reviewed: `<dataset-version>`
- Calibration report path: `ml/reports/triage_calibration_v0.1.0.md`
- Calibration report SHA-256: `<sha256>`
- Model version: `triage.cpt.v0.1.0`

## Bands approved

| Band | Approved (yes/no) | Notes |
|---|---|---|
| `self_care` | `<yes/no>` | `<notes>` |
| `routine` | `<yes/no>` | `<notes>` |
| `urgent` | `<yes/no>` | `<notes>` |
| `emergency` | `<yes/no>` | `<notes>` |

## Statement

I reviewed the closed category set, the urgency bands, the expert-curated CPTs
and the calibration report referenced above. I confirm that the bands are
priorities only, that the system never outputs diagnoses or doses, and that it
always offers an administrator handoff.

- Decision: `<approved | approved with changes | rejected>`
- Required changes / expiry for re-review: `<text>`
- Signature: `<signature>` (never commit a real signature; store per policy)