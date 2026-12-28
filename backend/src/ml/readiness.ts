import { mongo } from 'mongoose';
import { loadGrantedMlConsentUserIds } from '../ml-serving/consent-gate';
import { deriveLabel } from '../ml-serving/features/feature-engineering';
import { slotDateTime } from '../shared/utils/slot-generator.util';
import { readG5Evidence } from './g5-evidence';
import { resolveMlRoot } from './ml-paths';

export const MIN_VOLUME = 2000;
export const MIN_CONSENT = 0.95;
// 95%: las cancelaciones anteriores a `cancelledAt` son irrecuperables por diseño.
export const MIN_LABEL_COVERAGE = 0.95;

export type GateStatus = 'PASA' | 'NO PASA' | 'DESCONOCIDO';

export interface ReadinessGate {
  id: string;
  criterion: string;
  status: GateStatus;
  evidence: string;
  /** false = informativo: se muestra pero no bloquea el veredicto. */
  required?: boolean;
  /** Valores para recomponer criterion/evidence traducidos en el panel admin. */
  params?: Record<string, string | number | null>;
}

export interface Readiness {
  database: string;
  appointments: {
    total: number;
    real: number;
    synthetic: number;
    cancelled: number;
    cancelledWithTimestamp: number;
  };
  labels: { decidable: number; positives: number; labelRate: number | null };
  consent: {
    realPatients: number;
    consented: number;
    coverage: number;
    syntheticPatients: number;
    syntheticConsented: number;
    syntheticCoverage: number;
  };
  gates: ReadinessGate[];
  blocked: boolean;
}

export async function computeReadiness(db: mongo.Db): Promise<Readiness> {
  const appointments = db.collection('appointments');
  const g5 = readG5Evidence(resolveMlRoot());

  const total = await appointments.countDocuments();
  // La readiness se mide SOLO sobre citas reales: el fixture sintético nunca
  // debe contribuir a G2/G3.
  const realFilter = { isSynthetic: { $ne: true } };
  const real = await appointments.countDocuments(realFilter);
  const synthetic = total - real;

  const userIds = (await appointments.distinct(
    'userId',
    realFilter,
  )) as string[];
  const granted = await loadGrantedMlConsentUserIds(db);
  const consented = userIds.filter((id) => granted.has(id)).length;
  const coverage = userIds.length === 0 ? 0 : consented / userIds.length;

  const syntheticUserIds = (await appointments.distinct('userId', {
    isSynthetic: true,
  })) as string[];
  const syntheticConsented = syntheticUserIds.filter((id) =>
    granted.has(id),
  ).length;
  const syntheticCoverage =
    syntheticUserIds.length === 0
      ? 0
      : syntheticConsented / syntheticUserIds.length;

  const cancelled = await appointments.countDocuments({
    ...realFilter,
    cancelled: true,
  });
  const cancelledWithTimestamp = await appointments.countDocuments({
    ...realFilter,
    cancelled: true,
    cancelledAt: { $type: 'number' },
  });
  const labelCoverage =
    cancelled === 0 ? 1 : cancelledWithTimestamp / cancelled;

  const now = Date.now();
  let positives = 0;
  let decidable = 0;
  for (const doc of await appointments.find(realFilter).limit(5000).toArray()) {
    const label = deriveLabel(
      {
        cancelled: Boolean(doc.cancelled),
        cancelledAt: doc.cancelledAt ?? null,
        isCompleted: Boolean(doc.isCompleted),
        scheduledAt: slotDateTime(String(doc.slotDate), String(doc.slotTime)),
      },
      now,
    );
    if (label === null) continue;
    decidable += 1;
    if (label === 1) positives += 1;
  }

  const gates: ReadinessGate[] = [
    {
      id: 'G1',
      criterion: `appointments reales >= ${MIN_VOLUME}`,
      status: real >= MIN_VOLUME ? 'PASA' : 'NO PASA',
      evidence: `reales=${real} sinteticos=${synthetic} total=${total}`,
      params: { min: MIN_VOLUME, real, synthetic, total },
    },
    {
      id: 'G2',
      criterion: `consent ml_training >= ${MIN_CONSENT * 100}% de pacientes reales`,
      status: coverage >= MIN_CONSENT ? 'PASA' : 'NO PASA',
      evidence: `pacientes=${userIds.length} con_consent=${consented} cobertura=${(coverage * 100).toFixed(2)}%`,
      params: {
        pct: MIN_CONSENT * 100,
        patients: userIds.length,
        consented,
        coverage: (coverage * 100).toFixed(2),
      },
    },
    {
      id: 'G2s',
      criterion: 'consent ml_training en pacientes sinteticos (informativo)',
      status: 'PASA',
      required: false,
      evidence: `pacientes_sinteticos=${syntheticUserIds.length} con_consent=${syntheticConsented} cobertura=${(syntheticCoverage * 100).toFixed(2)}%`,
      params: {
        patients: syntheticUserIds.length,
        consented: syntheticConsented,
        coverage: (syntheticCoverage * 100).toFixed(2),
      },
    },
    {
      id: 'G3',
      criterion: `cancelledAt en >= ${MIN_LABEL_COVERAGE * 100}% de canceladas reales`,
      status: labelCoverage >= MIN_LABEL_COVERAGE ? 'PASA' : 'NO PASA',
      evidence: `canceladas=${cancelled} con_timestamp=${cancelledWithTimestamp}`,
      params: {
        pct: MIN_LABEL_COVERAGE * 100,
        cancelled,
        withTimestamp: cancelledWithTimestamp,
      },
    },
    {
      id: 'G3b',
      criterion: 'label_rate en muestra decidible (informativo)',
      status: 'PASA',
      required: false,
      evidence: `decidibles=${decidable} positivas=${positives} rate=${decidable === 0 ? 'n/a' : (positives / decidable).toFixed(4)}`,
      params: {
        decidable,
        positives,
        rate: decidable === 0 ? 'n/a' : (positives / decidable).toFixed(4),
      },
    },
    {
      id: 'G4',
      criterion: 'features sin PHI (allowlist + asserts)',
      status: 'PASA',
      evidence:
        'src/ml-serving/features + src/ml-serving/dataset/rows.ts (+specs)',
      params: {},
    },
    {
      id: 'G5',
      criterion: 'lint + prettier + jest + build',
      status: g5.status,
      evidence: g5.evidence,
      params: { detail: g5.evidence },
    },
  ];

  // Solo bloquean los gates requeridos: un gate DESCONOCIDO no es un pase.
  const blocked = gates.some(
    (gate) => gate.required !== false && gate.status !== 'PASA',
  );

  return {
    database: db.databaseName,
    appointments: {
      total,
      real,
      synthetic,
      cancelled,
      cancelledWithTimestamp,
    },
    labels: {
      decidable,
      positives,
      labelRate: decidable === 0 ? null : positives / decidable,
    },
    consent: {
      realPatients: userIds.length,
      consented,
      coverage,
      syntheticPatients: syntheticUserIds.length,
      syntheticConsented,
      syntheticCoverage,
    },
    gates,
    blocked,
  };
}
