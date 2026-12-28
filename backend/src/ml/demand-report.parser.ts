export interface DemandMetricRow {
  model: string;
  mae: number | null;
  rmse: number | null;
  r2: number | null;
}

export interface DemandReport {
  rows: number | null;
  weeks: number | null;
  specialities: number | null;
  trainRows: number | null;
  testRows: number | null;
  metrics: DemandMetricRow[];
  limitations: string[];
  inputSha256: string | null;
  source: string | null;
}

const section = (markdown: string, heading: string): string => {
  const start = markdown.indexOf(heading);
  if (start === -1) return '';
  const rest = markdown.slice(start + heading.length);
  const next = rest.search(/^## /m);
  return next === -1 ? rest : rest.slice(0, next);
};

const matchInt = (text: string, pattern: RegExp): number | null => {
  const match = text.match(pattern);
  return match ? Number(match[1]) : null;
};

const toNumber = (raw: string): number | null => {
  const value = Number(raw);
  return Number.isFinite(value) ? value : null;
};

const matchText = (text: string, pattern: RegExp): string | null => {
  const match = text.match(pattern);
  return match ? match[1] : null;
};

export function parseDemandReport(markdown: string): DemandReport {
  const metrics: DemandMetricRow[] = [];
  for (const line of section(markdown, '## Métricas').split(/\r?\n/)) {
    const cells = line
      .split('|')
      .slice(1, -1)
      .map((cell) => cell.trim());
    if (cells.length !== 4) continue;
    const [model, mae, rmse, r2] = cells;
    const row: DemandMetricRow = {
      model,
      mae: toNumber(mae),
      rmse: toNumber(rmse),
      r2: toNumber(r2),
    };
    // Cabecera y separador (---) no tienen MAE/RMSE numéricos; R2 puede faltar.
    if (row.mae === null || row.rmse === null) continue;
    metrics.push(row);
  }

  const limitations = section(markdown, '## Limitaciones')
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter((line) => line.startsWith('- '))
    .map((line) => line.slice(2).trim());

  return {
    rows: matchInt(markdown, /Filas evaluadas:\s*(\d+)/),
    weeks: matchInt(markdown, /Semanas:\s*(\d+)/),
    specialities: matchInt(markdown, /Especialidades:\s*(\d+)/),
    trainRows: matchInt(markdown, /Train:\s*(\d+)\s+filas/),
    testRows: matchInt(markdown, /Test:\s*(\d+)\s+filas/),
    metrics,
    limitations,
    inputSha256: matchText(markdown, /- sha256:\s*`([^`]+)`/),
    source: matchText(markdown, /- Source:\s*`([^`]+)`/),
  };
}
