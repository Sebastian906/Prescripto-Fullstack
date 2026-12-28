export interface DemandSeriesPoint {
  weekStart: string;
  total: number;
  bySpeciality: Record<string, number>;
}

export interface DemandSeries {
  specialities: string[];
  points: DemandSeriesPoint[];
}

export function parseDemandSeriesCsv(csv: string): DemandSeries {
  const lines = csv
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean);
  if (lines.length < 2) return { specialities: [], points: [] };

  const header = lines[0].split(',').map((cell) => cell.trim());
  const weekIdx = header.indexOf('week_start');
  const specIdx = header.indexOf('speciality_slug');
  const yIdx = header.indexOf('y');
  if (weekIdx === -1 || specIdx === -1 || yIdx === -1) {
    return { specialities: [], points: [] };
  }

  const specialities = new Set<string>();
  const byWeek = new Map<string, DemandSeriesPoint>();

  for (const line of lines.slice(1)) {
    const cells = line.split(',').map((cell) => cell.trim());
    const weekStart = cells[weekIdx];
    const speciality = cells[specIdx];
    const count = Number(cells[yIdx]);
    if (!weekStart || !speciality || !Number.isFinite(count)) continue;

    specialities.add(speciality);
    const point = byWeek.get(weekStart) ?? {
      weekStart,
      total: 0,
      // Null prototype: un slug como `constructor` no debe leer Object.prototype.
      bySpeciality: Object.create(null) as Record<string, number>,
    };
    point.bySpeciality[speciality] =
      (point.bySpeciality[speciality] ?? 0) + count;
    point.total += count;
    byWeek.set(weekStart, point);
  }

  return {
    specialities: [...specialities].sort(),
    points: [...byWeek.values()].sort((a, b) =>
      a.weekStart.localeCompare(b.weekStart),
    ),
  };
}

// slugs y fechas son ASCII controlados; sin escape CSV completo.
export function demandSeriesToCsv(series: DemandSeries): string {
  const header = ['week_start', 'total', ...series.specialities];
  const rows = series.points.map((point) => [
    point.weekStart,
    String(point.total),
    ...series.specialities.map((slug) => String(point.bySpeciality[slug] ?? 0)),
  ]);
  const lines = [header, ...rows].map((cells) => cells.join(','));
  // Mismo criterio que annual-report-csv.util: BOM + CRLF.
  return '\uFEFF' + lines.join('\r\n') + '\r\n';
}
