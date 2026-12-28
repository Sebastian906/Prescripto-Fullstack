// Traducciones EN de textos fijos emitidos por ml/registry y ml/reports.
// Clave = string original exacto; si un artefacto cambia, se muestra el original.
const EN = {
    'challenger gana si delta_auc >= 0.03, CI95 excluye 0 y Brier <= logistic + 0.02':
        'challenger wins if delta_auc >= 0.03, CI95 excludes 0 and Brier <= logistic + 0.02',
    '~2500 filas: muestra pequeña, intervalos amplios.':
        '~2500 rows: small sample, wide confidence intervals.',
    "desbalance de clases (labelRate=0.344); class_weight='balanced' donde aplica.":
        "class imbalance (labelRate=0.344); class_weight='balanced' where applicable.",
    '7 comparaciones contra logistic sin corrección por comparaciones múltiples; el umbral delta_auc=0.03 y el CI bootstrap son la salvaguarda.':
        '7 comparisons against logistic without multiple-comparison correction; the delta_auc=0.03 threshold and the bootstrap CI are the safeguard.',
    'split paciente-nivel 70/15/15: un paciente nunca cruza lados, pero reduce filas efectivas.':
        'patient-level 70/15/15 split: a patient never crosses sides, but it reduces effective rows.',
    'modelo entrenado solo con train; threshold Youden en validation y aplicado una sola vez al holdout.':
        'model trained on train only; Youden threshold on validation, applied once to holdout.',
    'bootstrap CI95 por paciente (n_boot=1000) sobre el holdout; remuestrea pacientes, no filas.':
        'per-patient bootstrap CI95 (n_boot=1000) on holdout; resamples patients, not rows.',
    'KNN y GaussianNB sin calibración post-hoc; Brier es el diagnóstico.':
        'KNN and GaussianNB without post-hoc calibration; Brier is the diagnostic.',
    'ningún modelo se exporta; el serving sigue usando logistic.':
        'no model is exported; serving keeps using logistic.',
    'conclusive=false mientras source!=mongo, nRows<2000, consent<0.95 o falte la salida de ml:gates: el dataset sintético no puede sostener la decisión.':
        'conclusive=false while source!=mongo, nRows<2000, consent<0.95 or ml:gates output is missing: the synthetic dataset cannot support the decision.',
    'Con ~2.500 citas en ~26 semanas, la serie semanal por especialidad puede quedar por debajo de 30 puntos y ser muy dispersa.':
        'With ~2,500 appointments over ~26 weeks, the weekly series per speciality may fall below 30 points and be very sparse.',
    'La agregación semanal es preferible a la diaria: menos sparse, series más estables.':
        'Weekly aggregation is preferable to daily: less sparse, more stable series.',
    '`speciality_slug` one-hot evita asumir orden entre especialidades, pero con series cortas puede sobreajustar; Ridge lo mitiga.':
        'one-hot `speciality_slug` avoids assuming order between specialities, but with short series it can overfit; Ridge mitigates it.',
    'Las features de calendario son lineales; no capturan estacionalidad compleja. Un modelo por especialidad o jerárquico queda fuera de alcance.':
        'calendar features are linear; they do not capture complex seasonality. A per-speciality or hierarchical model is out of scope.',
    'Si el dataset es sintético o externo, las métricas son de referencia y no evidencia de demanda real.':
        'If the dataset is synthetic or external, metrics are for reference and not evidence of real demand.',
}

export function translateMlArtifactText(text, locale) {
    if (locale !== 'en' || typeof text !== 'string') return text
    return EN[text] ?? text
}
