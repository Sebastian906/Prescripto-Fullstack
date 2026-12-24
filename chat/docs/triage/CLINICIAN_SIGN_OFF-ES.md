# Plantilla de firma clínica — bandas de urgencia

Estado: **SIN FIRMA** (placeholder; no fabricar firmas).

- Nombre del revisor: `<clínico>`
- Licencia / credencial: `<licencia>`
- Rol / especialidad: `<rol>`
- Fecha (UTC, ISO-8601): `<YYYY-MM-DD>`
- Versión del dataset: `<dataset-version>`
- Reporte de calibración: `ml/reports/triage_calibration_v0.1.0.md`
- SHA-256 del reporte: `<sha256>`
- Versión del modelo: `triage.cpt.v0.1.0`

## Bandas aprobadas

| Banda | Aprobada (sí/no) | Notas |
|---|---|---|
| `self_care` | `<sí/no>` | `<notas>` |
| `routine` | `<sí/no>` | `<notas>` |
| `urgent` | `<sí/no>` | `<notas>` |
| `emergency` | `<sí/no>` | `<notas>` |

## Declaración

Revisé el conjunto cerrado de categorías, las bandas de urgencia, los CPT
curados por expertos y el reporte de calibración referenciado. Confirmo que las
bandas son solo prioridades, que el sistema nunca emite diagnósticos ni dosis y
que siempre ofrece contacto con un administrador.

- Decisión: `<aprobado | aprobado con cambios | rechazado>`
- Cambios requeridos / expiración para revisión: `<texto>`
- Firma: `<firma>` (no commitear firmas reales; guardar según política)