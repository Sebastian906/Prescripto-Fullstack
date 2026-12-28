import {
  demandSeriesToCsv,
  parseDemandSeriesCsv,
} from 'src/ml/demand-series.parser';

describe('demand-series parser', () => {
  const csv = [
    'week_start,speciality_slug,y,lag_1_week',
    '2026-06-08,dermatologist,13,',
    '2026-06-08,neurologist,5,',
    '2026-06-15,dermatologist,20,13',
  ].join('\n');

  it('agrega por semana y especialidad', () => {
    expect(parseDemandSeriesCsv(csv)).toEqual({
      specialities: ['dermatologist', 'neurologist'],
      points: [
        {
          weekStart: '2026-06-08',
          total: 18,
          bySpeciality: { dermatologist: 13, neurologist: 5 },
        },
        {
          weekStart: '2026-06-15',
          total: 20,
          bySpeciality: { dermatologist: 20 },
        },
      ],
    });
  });

  it('acepta slugs que existen en Object.prototype', () => {
    const parsed = parseDemandSeriesCsv(
      ['week_start,speciality_slug,y', '2026-06-08,constructor,4'].join('\n'),
    );
    expect(parsed.points[0].bySpeciality.constructor).toBe(4);
    expect(parsed.points[0].total).toBe(4);
  });

  it('exporta CSV resumen con BOM y CRLF', () => {
    const out = demandSeriesToCsv(parseDemandSeriesCsv(csv));
    expect(out.startsWith('\uFEFF')).toBe(true);
    expect(out.replace(/^\uFEFF/, '').split('\r\n')[0]).toBe(
      'week_start,total,dermatologist,neurologist',
    );
    expect(out.split('\r\n')[1]).toBe('2026-06-08,18,13,5');
  });
});
