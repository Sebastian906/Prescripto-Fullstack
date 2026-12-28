import { parseDemandReport } from 'src/ml/demand-report.parser';

describe('parseDemandReport', () => {
  const md = [
    '# Demand / Lead-Time Regression Report',
    '- Filas evaluadas: 130',
    '- Semanas: 26',
    '- Especialidades: 5',
    '- Train: 80 filas (2026-07-06 → 2026-10-19)',
    '- Test: 30 filas (2026-10-26 → 2026-11-30)',
    '',
    '## Manifest',
    '',
    '- Source: `mongo`',
    '- sha256: `abc123`',
    '',
    '## Métricas',
    '',
    '| Modelo / baseline | MAE | RMSE | R2 |',
    '| --- | ---: | ---: | ---: |',
    '| naive_mean | 4.3708 | 5.0808 | -0.0501 |',
    '| linear_regression | 4.0762 | 5.0248 | -0.0271 |',
    '| constant_r2_missing | 5.0000 | 6.0000 | n/a |',
    '',
    '## Limitaciones',
    '',
    '- Con ~2.500 citas la serie puede ser dispersa.',
    '- Métricas de referencia si el origen es sintético.',
    '',
    '## Datos externos',
    '- no debe aparecer',
  ].join('\n');

  it('extrae métricas, filas y limitaciones del reporte', () => {
    expect(parseDemandReport(md)).toEqual({
      rows: 130,
      weeks: 26,
      specialities: 5,
      trainRows: 80,
      testRows: 30,
      metrics: [
        {
          model: 'naive_mean',
          mae: 4.3708,
          rmse: 5.0808,
          r2: -0.0501,
        },
        {
          model: 'linear_regression',
          mae: 4.0762,
          rmse: 5.0248,
          r2: -0.0271,
        },
        {
          model: 'constant_r2_missing',
          mae: 5,
          rmse: 6,
          r2: null,
        },
      ],
      limitations: [
        'Con ~2.500 citas la serie puede ser dispersa.',
        'Métricas de referencia si el origen es sintético.',
      ],
      inputSha256: 'abc123',
      source: 'mongo',
    });
  });
});
