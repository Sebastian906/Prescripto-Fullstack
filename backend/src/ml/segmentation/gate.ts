export type GateStatus = 'PASA' | 'NO PASA' | 'DESCONOCIDO';

export interface GateRow {
  id: string;
  criterion: string;
  status: GateStatus;
  evidence: string;
  required?: boolean;
}

export interface GatesReport {
  blocked: boolean;
  gates: GateRow[];
}

export interface SegmentationDecision {
  run: boolean;
  reason: string;
}

const STATUSES: GateStatus[] = ['PASA', 'NO PASA', 'DESCONOCIDO'];

// El reporte debe traer todos los gates requeridos: un JSON truncado no autoriza.
const REQUIRED_GATE_IDS = ['G1', 'G2', 'G3', 'G4', 'G5'] as const;

/** Valida la salida de `pnpm ml:gates --json`. No confía en la forma. */
export function parseGatesReport(raw: string): GatesReport {
  const parsed: unknown = JSON.parse(raw);
  if (!parsed || typeof parsed !== 'object') {
    throw new Error('gates.json: se esperaba un objeto');
  }
  const { blocked, gates } = parsed as { blocked?: unknown; gates?: unknown };
  if (typeof blocked !== 'boolean' || !Array.isArray(gates)) {
    throw new Error(
      'gates.json: faltan blocked/gates (usa: pnpm ml:gates --json)',
    );
  }
  const rows: GateRow[] = gates.map((gate, index) => {
    const row = gate as Partial<GateRow>;
    if (
      typeof row.id !== 'string' ||
      typeof row.status !== 'string' ||
      !STATUSES.includes(row.status)
    ) {
      throw new Error(`gates.json: fila ${index} inválida`);
    }
    return {
      id: row.id,
      criterion: typeof row.criterion === 'string' ? row.criterion : '',
      status: row.status,
      evidence: typeof row.evidence === 'string' ? row.evidence : '',
      required: row.required,
    };
  });
  return { blocked, gates: rows };
}

/** Solo bloquean los gates requeridos: un `DESCONOCIDO` no es un pase. */
export function blockingGates(report: GatesReport): GateRow[] {
  return report.gates.filter(
    (gate) => gate.required !== false && gate.status !== 'PASA',
  );
}

/**
 * El flag es el gate de ejecución: por defecto `off`. Aun con `on`, un gate
 * F-04 requerido distinto de `PASA` bloquea y no se escribe nada.
 */
export function segmentationVerdict(
  report: GatesReport,
  driver: string | undefined,
): SegmentationDecision {
  if (driver !== 'on') {
    return {
      run: false,
      reason: `ML_SEGMENTATION_DRIVER=${driver ?? 'unset'}; por defecto está off. No se agrega ni se clusteriza.`,
    };
  }
  const missing = REQUIRED_GATE_IDS.filter(
    (id) => !report.gates.some((gate) => gate.id === id),
  );
  if (missing.length > 0) {
    return {
      run: false,
      reason: `gates.json incompleto: faltan ${missing.join(', ')}. Non-finding: no se autoriza.`,
    };
  }
  const blocking = blockingGates(report);
  if (report.blocked || blocking.length > 0) {
    const detail = blocking.length
      ? blocking.map((gate) => `${gate.id}=${gate.status}`).join(', ')
      : 'blocked=true';
    return {
      run: false,
      reason: `F-04 no PASA (${detail}). Non-finding: no se escribe ningún artefacto.`,
    };
  }
  return {
    run: true,
    reason:
      'F-04 en PASA y driver on: se permite agregar; el clustering sigue siendo offline y explícito.',
  };
}
