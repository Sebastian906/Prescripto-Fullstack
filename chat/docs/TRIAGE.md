# Gated Bayesian urgency triage (deferred)

Status: **GATED / DEFERRED**. F-04 is reported complete by the owner, but this
module still requires an approved calibration report and clinician sign-off on
the urgency bands before its runtime gates may open.

## Scope

- Small presence-only naive-Bayes network: closed symptom categories -> ordinal
  urgency band. It only prioritizes; it never diagnoses and never outputs doses.
- Out of scope: MDP, HMM, RL, free-text nodes, named conditions, prescriptions.
- No API/WS route is added. The only runtime hook is inside the existing
  `contextualFallback` branch of `chat/internal/bot/engine.go`.

## Closed category set (12, `snake_case`)

`fever`, `cough`, `dyspnea`, `chest_pain`, `abdominal_pain`, `headache`,
`dizziness`, `nausea_vomiting`, `diarrhea`, `rash`, `injury_trauma`,
`mental_status_change`.

Unknown tokens are rejected (`ErrUnknownCategory`). Calibration rows use the
same enum only; raw `content` is forbidden.

## Urgency bands (ordinal)

`self_care` < `routine` < `urgent` < `emergency`. Bands are priorities, not
diagnoses. Output contract:

```json
{
  "band": "urgent",
  "confidence": 0.42,
  "categories": ["chest_pain"],
  "handoff_offered": true,
  "diagnoses": null,
  "doses": null,
  "model_version": "triage.cpt.v0.1.0"
}
```

## Bayes net

- Nodes: latent `band` (4 values) + 12 binary category nodes from the closed set.
- Edges: `band -> category` (naive-Bayes conditional independence).
- CPT source: **expert-curated priors + presence-only likelihoods** in
  `chat/internal/triage/network.go`; not learned (no labeled triage dataset
  exists in `ml/registry`).
- Versioning: `triage.ModelVersion = "triage.cpt.v0.1.0"`. Any CPT edit bumps
  the version and requires a new calibration report + clinician sign-off.
- Inference: deterministic log-space posterior over bands; canonical category
  ordering; confidence is the top-band posterior.

## Runtime gates (fail-closed)

`triage.MaybeUrgency` is a no-op unless **all** are true:

1. `CHAT_TRIAGE_ENABLED=true`
2. `ML_FEATURE_STORE_ENABLED=true`
3. `CHAT_TRIAGE_DEADLINE` is a valid RFC3339 timestamp not yet passed

`cmd/server` wires `triage.SetGate(cfg.TriageActive)`. With no gate configured
(botcheck, unit tests, default env) the hook returns `ok=false` and the keyword
fallback response is unchanged. When open and categories are matched, the
fallback text is replaced by a band hint plus the localized admin-handoff offer.

## PII controls

- Triage inference accepts closed category enums only.
- `MatchCategories` is the only function that reads user text; it runs in
  memory at the chat boundary and returns enums only, with no logging/storage.
- Calibration samples contain categories + label only. Never raw `content`,
  names, ids, tokens or PHI. De-identify / hash or use consented ids for any
  real calibration export; keep it in a separate path from the patient DB.
- Do not log categories linked to `userId`.

## Calibration harness

```bash
cd chat
mkdir -p ../ml/reports
go run ./cmd/triagecalib -input testdata/triage_demo_samples.jsonl -dataset DEMO-ONLY
go run ./cmd/triagecalib -input <approved.jsonl> -dataset <dataset-version> -out ../ml/reports/triage_calibration_v0.1.0.md
```

`triagecalib` uses `os.WriteFile` and does not create parent directories; create
`../ml/reports` first. A non-demo `-dataset` requires an explicit `-input`, and
the bundled demo fixture must always be reported as `DEMO-ONLY`.

`testdata/triage_demo_samples.jsonl` is synthetic demo data only. Reports from
it are **DEMO-ONLY** and cannot support deployment. Report template:
`chat/docs/triage/CALIBRATION_TEMPLATE.md`; target path for a real report:
`ml/reports/triage_calibration_v0.1.0.md`.

## Rollout validation boundary

Category-level calibration does not validate the message-to-category extractor
or the rendered advice. Before opening the gates, test the extraction boundary
with explicit denials, uncertainty and contractions (for example `No chest
pain`, `no responde`, `can't breathe`) and verify that the active response path
never presents a denied symptom as positive urgency. Keep the gates closed
until this boundary check and clinician sign-off are recorded.

## Dataset status

`ml/registry` contains no-show, Synthea synthetic, demand seed and benchmark
v0.1.0 artifacts. None is a symptom -> urgency dataset; the ~2500 seeded
appointments are scheduling records. See `ml/registry/triage/README.md` for the
acquisition contract and licensing/PII caveats.

## CI verification

```bash
cd chat
gofmt -l .
go vet ./...
go test ./internal/... ./cmd/...
go run ./cmd/botcheck --json
```

No JS package is touched by this change.