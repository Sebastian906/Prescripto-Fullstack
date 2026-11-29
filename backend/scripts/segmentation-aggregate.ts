import 'dotenv/config';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import mongoose, { mongo } from 'mongoose';
import { mongoUri, parseArgs, sha256Hex } from '../src/ml-serving/cli';
import { loadGrantedMlConsentUserIds } from '../src/ml-serving/consent-gate';
import {
  leadTimeDays,
  timeBand,
} from '../src/ml-serving/features/feature-engineering';
import {
  parseGatesReport,
  segmentationVerdict,
} from '../src/ml/segmentation/gate';
import { slotDateTime } from '../src/shared/utils/slot-generator.util';

const PROJECTION = {
  userId: 1,
  slotDate: 1,
  slotTime: 1,
  date: 1,
  docData: 1,
} as const;

interface RawRow {
  userId?: string;
  slotDate?: string;
  slotTime?: string;
  date?: number;
  docData?: { speciality?: unknown };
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

  const version = args.get('--version') ?? 'v0.1.0';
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
      .map((doc) => String((doc as { name?: unknown }).name ?? '').trim())
      .filter((name) => name.length > 0),
  );
  const docs = (await db
    .collection('appointments')
    .find({ isSynthetic: { $ne: true } }, { projection: PROJECTION })
    .toArray()) as unknown as RawRow[];

  const rows: Array<{
    timeBand: string;
    leadTimeDays: number;
    speciality: string;
  }> = [];
  for (const doc of docs) {
    const userId = String(doc.userId ?? '');
    if (!granted.has(userId)) continue;
    const scheduledAt = slotDateTime(
      String(doc.slotDate),
      String(doc.slotTime),
    );
    if (Number.isNaN(scheduledAt.getTime())) continue;
    rows.push({
      timeBand: timeBand(scheduledAt),
      leadTimeDays: leadTimeDays(Number(doc.date), scheduledAt),
      speciality: specialityOf(doc, specialities),
    });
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
    notes: [
      'features: timeBand + leadTimeDays + speciality; sin identificadores',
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
