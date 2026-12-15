import 'dotenv/config';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import mongoose, { mongo } from 'mongoose';
import { mongoUri, parseArgs, sha256Hex } from '../src/ml-serving/cli';
import { loadGrantedMlConsentUserIds } from '../src/ml-serving/consent-gate';
import {
  DEFAULT_HORIZON_HOURS,
  emptyHistory,
  historyFeatures,
  leadTimeDays,
  observe,
  outcomeOf,
  predictionCutoff,
  resolvedAtMs,
  timeBand,
  weekdayOf,
  type HistoryState,
  type ResolvedOutcome,
} from '../src/ml-serving/features/feature-engineering';
import {
  parseGatesReport,
  segmentationVerdict,
} from '../src/ml/segmentation/gate';
import { slotDateTime } from '../src/shared/utils/slot-generator.util';

const PROJECTION: Record<string, 1> = {
  userId: 1,
  slotDate: 1,
  slotTime: 1,
  date: 1,
  cancelled: 1,
  cancelledAt: 1,
  isCompleted: 1,
  'docData.speciality': 1,
};

interface RawRow {
  userId?: string;
  slotDate?: string;
  slotTime?: string;
  date?: number;
  cancelled?: boolean;
  cancelledAt?: number | null;
  isCompleted?: boolean;
  docData?: { speciality?: unknown };
}

interface SegmentationRow {
  timeBand: string;
  weekday: number;
  leadTimeDays: number;
  priorCount: number;
  priorCancelRate: number;
  priorNoShowRate: number;
  speciality: string;
}

// Solo nombres del catálogo `specialities`; cualquier texto libre cae a unknown.
function specialityOf(doc: RawRow, allowed: ReadonlySet<string>): string {
  const value = doc.docData?.speciality;
  if (typeof value !== 'string') return 'unknown';
  const clean = value.trim();
  return allowed.has(clean) ? clean : 'unknown';
}

async function main(): Promise<void> {
  const args = parseArgs();
  const gatesPath = args.get('--gates');
  if (!gatesPath) {
    console.error('Falta --gates <ruta a la salida de: pnpm ml:gates --json>');
    process.exit(2);
  }
  const gates = parseGatesReport(readFileSync(resolve(gatesPath), 'utf8'));
  const verdict = segmentationVerdict(
    gates,
    process.env.ML_SEGMENTATION_DRIVER,
  );
  if (!verdict.run) {
    console.error(`Segmentación bloqueada: ${verdict.reason}`);
    process.exit(2);
  }

  const version = args.get('--version') ?? 'v0.2.0';
  const out = resolve(
    process.cwd(),
    args.get('--out') ??
      `../ml/registry/segmentation-features-${version}.jsonl`,
  );

  await mongoose.connect(mongoUri(args.get('--db')));
  const db = mongoose.connection.db as mongo.Db;
  const granted = await loadGrantedMlConsentUserIds(db);
  const specialities = new Set<string>(
    (
      await db
        .collection('specialities')
        .find({}, { projection: { name: 1 } })
        .toArray()
    )
      .map((doc) => {
        const name = (doc as { name?: unknown }).name;
        return typeof name === 'string' ? name.trim() : '';
      })
      .filter((name) => name.length > 0),
  );
  const docs = (await db
    .collection('appointments')
    .find({ isSynthetic: { $ne: true } }, { projection: PROJECTION })
    .toArray()) as unknown as RawRow[];

  const ordered = docs
    .map((doc) => ({
      doc,
      scheduledAt: slotDateTime(String(doc.slotDate), String(doc.slotTime)),
    }))
    .filter((item) => !Number.isNaN(item.scheduledAt.getTime()))
    .filter((item) => granted.has(String(item.doc.userId ?? '')))
    .sort((a, b) => a.scheduledAt.getTime() - b.scheduledAt.getTime());

  const now = Date.now();
  const history = new Map<string, HistoryState>();
  const pending: Array<{
    userId: string;
    resolvedAt: number;
    outcome: ResolvedOutcome;
  }> = [];
  const rows: SegmentationRow[] = [];

  // Un desenlace solo entra al historial si ya se conocía en el corte de la
  // cita que se puntúa (slot - horizonte). Nunca se ve a sí misma.
  const drain = (cutoff: number): void => {
    for (let index = pending.length - 1; index >= 0; index -= 1) {
      const item = pending[index];
      if (item.resolvedAt > cutoff) continue;
      const state = history.get(item.userId) ?? emptyHistory();
      observe(state, item.outcome);
      history.set(item.userId, state);
      pending.splice(index, 1);
    }
  };

  for (const { doc, scheduledAt } of ordered) {
    const userId = String(doc.userId ?? '');
    const input = {
      cancelled: Boolean(doc.cancelled),
      cancelledAt: doc.cancelledAt ?? null,
      isCompleted: Boolean(doc.isCompleted),
      scheduledAt,
    };

    drain(predictionCutoff(scheduledAt));

    const state = history.get(userId) ?? emptyHistory();
    rows.push({
      timeBand: timeBand(scheduledAt),
      weekday: weekdayOf(scheduledAt),
      leadTimeDays: leadTimeDays(Number(doc.date), scheduledAt),
      ...historyFeatures(state),
      speciality: specialityOf(doc, specialities),
    });

    const resolvedAt = resolvedAtMs(input);
    // Un desenlace con timestamp futuro todavía no es historial. El drain lo
    // incorpora cuando su resolvedAt cae antes del cutoff de la fila.
    if (resolvedAt > now) continue;
    const outcome = outcomeOf(input, now);
    if (outcome !== null) {
      pending.push({ userId, resolvedAt, outcome });
    }
  }

  if (rows.length === 0) {
    console.error('Sin filas: revisa G1/G2 con pnpm ml:gates.');
    await mongoose.disconnect();
    process.exit(2);
  }

  const jsonl = `${rows.map((row) => JSON.stringify(row)).join('\n')}\n`;
  mkdirSync(dirname(out), { recursive: true });
  writeFileSync(out, jsonl, 'utf8');

  const manifest = {
    version,
    sha256: sha256Hex(jsonl),
    nRows: rows.length,
    createdAt: new Date().toISOString(),
    source: 'mongo',
    gatesPassed: true,
    consentFilter: true,
    features: [
      'timeBand',
      'weekday',
      'leadTimeDays',
      'priorCount',
      'priorCancelRate',
      'priorNoShowRate',
      'speciality',
    ],
    historyCutoffHours: DEFAULT_HORIZON_HOURS,
    notes: [
      'features: timeBand + weekday + leadTimeDays + prior bands + speciality; sin identificadores',
      `prior* leakage-safe: solo desenlaces resueltos antes de slot-${DEFAULT_HORIZON_HOURS}h`,
      'solo citas reales con consentimiento ml_training',
    ],
  };
  // Mismo criterio que Path.stem de Python: quita el último sufijo del archivo.
  const manifestPath = `${out.replace(/\.[^./\\]+$/, '')}.manifest.json`;
  writeFileSync(manifestPath, `${JSON.stringify(manifest, null, 2)}\n`);

  console.log(
    `${version}: ${rows.length} filas, sha256=${manifest.sha256.slice(0, 12)}…`,
  );
  console.log(`Escrito en ${out}`);

  await mongoose.disconnect();
}

main().catch(async (error) => {
  console.error(error);
  await mongoose.disconnect().catch(() => undefined);
  process.exit(1);
});
