# Triage dataset registry (gated, no data committed)

This folder is a **contract only**. No triage dataset is present in the repo,
and nothing may be downloaded automatically. Acquisition requires a human
approval step and a separate artifact path from the patient database.

## Why existing artifacts do not qualify

`ml/registry` contains:

- `dataset-v0.1.0.jsonl` + manifest: no-show appointment benchmark.
- `demand-synthea.csv`: synthetic demand data.
- `demand-seed.csv`: demand seed.
- `benchmark-v0.1.0.json`: supervised benchmark summary.

None is a symptom-category -> urgency-band dataset. The ~2500 seeded
appointments are scheduling records, not triage labels.

## Candidate sources

1. **Expert-curated CPT prior + small clinician-labeled synthetic scenarios**
   - Preferred: categories-only scenarios, blinded band labels, report
     inter-rater agreement (Cohen's kappa).
   - Lowest PII risk; no external redistribution constraints beyond the
     project's own review policy.
2. **Public de-identified ED triage dataset (e.g., MIMIC-IV-ED or equivalent)**
   - Requires PhysioNet credentialing, IRB/DUA approval, and license compliance.
   - Never mix with the patient MongoDB; store under a separate path/database
     and never commit raw records.
   - Verify redistribution terms before copying any row into `ml/registry`.

## Required metadata for any approved dataset

- `dataset_version`: `<dataset-version>`
- `provenance`: source name, URL/license, acquisition date, approval reference
- `license`: `<license id>` and redistribution constraints
- `sha256`: `<checksum of the categories-only JSONL>`
- `deidentification`: method, reviewer, and confirmation that no raw free text
  or PHI is present
- `rows`: only `{"categories":["<closed enum>"],"label":"<band>"}`

## Calibration run (after human-approved acquisition)

```bash
cd chat
mkdir -p ../ml/reports
go run ./cmd/triagecalib -input <approved.jsonl> -dataset <dataset-version> -out ../ml/reports/triage_calibration_v0.1.0.md
```

`os.WriteFile` does not create parent directories, so create `../ml/reports`
before running the report command. The bundled demo fixture must remain
reported as `DEMO-ONLY`.

Generate the calibration report, obtain clinician sign-off in
`chat/docs/triage/CLINICIAN_SIGN_OFF.md`, then decide whether to open the
runtime gates (`CHAT_TRIAGE_ENABLED`, `ML_FEATURE_STORE_ENABLED`,
`CHAT_TRIAGE_DEADLINE`).
