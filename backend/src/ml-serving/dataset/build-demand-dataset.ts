import 'dotenv/config';
import { execSync } from 'node:child_process';
import { mkdirSync, writeFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import mongoose, { mongo } from 'mongoose';
import { mongoUri, parseArgs, sha256Hex } from '../cli';
import { loadGrantedMlConsentUserIds } from '../consent-gate';

const DAY_MS = 86_400_000;
const MIN_CONSENT_COVERAGE = 0.95;

// Solo campos no-PHI. `docData.speciality` es el fallback denormalizado.
const PROJECTION = {
  userId: 1,
  docId: 1,
  slotDate: 1,
  isSynthetic: 1,
  'docData.speciality': 1,
} as const;

interface RawDemandAppointment {
  _id: unknown;
  userId: string;
  docId: string;
  slotDate: string;
  isSynthetic?: boolean;
  docData?: { speciality?: string };
}

interface DemandRow {
  week_start: string;
  speciality_slug: string;
  y: number;
  lag_1_week: number | null;
  lag_2_week: number | null;
  lag_4_week: number | null;
  rolling_mean_4_week: number | null;
  week_of_year: number;
  month: number;
}

interface DemandManifest {
  version: string;
  sha256: string;
  target: 'weekly_appointment_count_per_speciality';
  nRows: number;
  nWeeks: number;
  nSpecialities: number;
  createdAt: string;
  gitCommit: string | null;
  source: 'mongo' | 'synthetic' | 'mixed';
  includeSynthetic: boolean;
  consentFilter: true;
  consentCoverage: number;
  notes: string[];
}

const COLUMNS: Array<keyof DemandRow> = [
  'week_start',
  'speciality_slug',
  'y',
  'lag_1_week',
  'lag_2_week',
  'lag_4_week',
  'rolling_mean_4_week',
  'week_of_year',
  'month',
];

// Denylist por substring: pilla patientName, doctorEmail, etc.
const PHI_TERMS = [
  'userid',
  'patientid',
  'patientkey',
  'name',
  'email',
  'phone',
  'address',
  'dob',
  'gender',
  'notes',
  'freetext',
  'cancellationreason',
  'userdata',
  'docdata',
];

function assertNoPhiColumns(row: Record<string, unknown>): void {
  for (const key of Object.keys(row)) {
    const lower = key.toLowerCase();
    if (PHI_TERMS.some((term) => lower.includes(term))) {
      throw new Error(`columna prohibida (posible PHI): ${key}`);
    }
  }
}

function slugify(value: string): string {
  const slug = value
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '');
  return slug || 'unknown';
}

// `slotDate` legacy es "D/M/YYYY"; se normaliza a UTC para no depender del TZ.
function parseSlotDate(slotDate: string): number | null {
  const [day, month, year] = slotDate
    .replace(/\//g, '_')
    .split('_')
    .map(Number);
  if (!day || !month || !year) return null;
  const ms = Date.UTC(year, month - 1, day);
  if (!Number.isFinite(ms)) return null;
  const date = new Date(ms);
  // Date.UTC normaliza 31/02 a marzo: exige que la fecha se mantenga.
  if (
    date.getUTCFullYear() !== year ||
    date.getUTCMonth() !== month - 1 ||
    date.getUTCDate() !== day
  ) {
    return null;
  }
  return ms;
}

function weekStartMs(ms: number): number {
  const day = new Date(ms).getUTCDay(); // 0=domingo
  return ms - ((day + 6) % 7) * DAY_MS; // lunes
}

function isoDate(ms: number): string {
  return new Date(ms).toISOString().slice(0, 10);
}

function weekOfYear(ms: number): number {
  const date = new Date(ms);
  // ISO 8601: el jueves de la semana decide el año de la semana.
  const thursday = new Date(
    Date.UTC(date.getUTCFullYear(), date.getUTCMonth(), date.getUTCDate()),
  );
  const day = thursday.getUTCDay() || 7; // lunes=1 … domingo=7
  thursday.setUTCDate(thursday.getUTCDate() + 4 - day);
  const yearStart = Date.UTC(thursday.getUTCFullYear(), 0, 1);
  return Math.ceil(((thursday.getTime() - yearStart) / DAY_MS + 1) / 7);
}

function monthOf(ms: number): number {
  return new Date(ms).getUTCMonth() + 1;
}

function csvCell(value: string | number | null): string {
  if (value === null) return '';
  const text = String(value);
  return /[",\n]/.test(text) ? `"${text.replace(/"/g, '""')}"` : text;
}

function toCsv(rows: DemandRow[]): string {
  const lines = [COLUMNS.join(',')];
  for (const row of rows) {
    assertNoPhiColumns(row as unknown as Record<string, unknown>);
    lines.push(COLUMNS.map((column) => csvCell(row[column])).join(','));
  }
  return `${lines.join('\n')}\n`;
}

function gitCommit(): string | null {
  try {
    return execSync('git rev-parse HEAD', { encoding: 'utf8' }).trim();
  } catch {
    return null;
  }
}

interface SpecialityLookup {
  byDoctor: Map<string, string>;
  resolve: (raw: string) => string;
}

// doctors.speciality es texto libre; se intenta name -> slug y, si falla, slugify.
async function loadSpecialityLookup(db: mongo.Db): Promise<SpecialityLookup> {
  const doctors = (await db
    .collection('doctors')
    .find({}, { projection: { _id: 1, speciality: 1 } })
    .toArray()) as unknown as Array<{ _id: unknown; speciality?: string }>;
  const specialities = (await db
    .collection('specialities')
    .find({}, { projection: { name: 1, slug: 1 } })
    .toArray()) as unknown as Array<{ name?: string; slug?: string }>;

  const nameToSlug = new Map<string, string>();
  const slugSet = new Set<string>();
  for (const speciality of specialities) {
    const name = String(speciality.name ?? '').trim();
    const slug = String(speciality.slug ?? '').trim();
    if (name && slug) nameToSlug.set(name.toLowerCase(), slug);
    if (slug) slugSet.add(slug);
  }

  const resolve = (raw: string): string => {
    const value = raw.trim();
    if (!value) return 'unknown';
    return (
      nameToSlug.get(value.toLowerCase()) ??
      (slugSet.has(value) ? value : slugify(value))
    );
  };

  const byDoctor = new Map<string, string>();
  for (const doctor of doctors) {
    const slug = resolve(String(doctor.speciality ?? ''));
    if (slug !== 'unknown') byDoctor.set(String(doctor._id), slug);
  }
  return { byDoctor, resolve };
}

interface BuildResult {
  rows: DemandRow[];
  dropped: number;
  realAppointments: number;
  syntheticAppointments: number;
  nWeeks: number;
  nSpecialities: number;
}

function buildDemandRows(
  docs: RawDemandAppointment[],
  granted: Set<string>,
  specialityLookup: SpecialityLookup,
  includeSynthetic: boolean,
): BuildResult {
  let dropped = 0;
  let realAppointments = 0;
  let syntheticAppointments = 0;
  const weekly = new Map<string, number>();
  const specialities = new Set<string>();
  let minWeek = Number.POSITIVE_INFINITY;
  let maxWeek = Number.NEGATIVE_INFINITY;

  for (const doc of docs) {
    if (doc.isSynthetic && !includeSynthetic) {
      dropped += 1;
      continue;
    }

    // Consent gate: sin consentimiento vigente no entra ni una cita.
    const userId = String(doc.userId);
    if (!granted.has(userId)) {
      dropped += 1;
      continue;
    }

    const ms = parseSlotDate(String(doc.slotDate));
    if (ms === null) {
      dropped += 1;
      continue;
    }

    const docId = String(doc.docId);
    const speciality =
      specialityLookup.byDoctor.get(docId) ??
      specialityLookup.resolve(String(doc.docData?.speciality ?? ''));
    if (speciality === 'unknown') {
      dropped += 1;
      continue;
    }

    const week = weekStartMs(ms);
    const key = `${speciality}|${week}`;
    weekly.set(key, (weekly.get(key) ?? 0) + 1);
    specialities.add(speciality);
    minWeek = Math.min(minWeek, week);
    maxWeek = Math.max(maxWeek, week);

    if (doc.isSynthetic) syntheticAppointments += 1;
    else realAppointments += 1;
  }

  if (weekly.size === 0) {
    return {
      rows: [],
      dropped,
      realAppointments,
      syntheticAppointments,
      nWeeks: 0,
      nSpecialities: 0,
    };
  }

  // Rejilla semanal continua: las semanas sin citas valen 0, no desaparecen.
  const weeks: number[] = [];
  for (let week = minWeek; week <= maxWeek; week += 7 * DAY_MS) {
    weeks.push(week);
  }

  const rows: DemandRow[] = [];
  for (const speciality of [...specialities].sort()) {
    const series = weeks.map(
      (week) => weekly.get(`${speciality}|${week}`) ?? 0,
    );
    for (let index = 0; index < weeks.length; index += 1) {
      const lag1 = index >= 1 ? series[index - 1] : null;
      const lag2 = index >= 2 ? series[index - 2] : null;
      const lag4 = index >= 4 ? series[index - 4] : null;
      const rolling =
        index >= 4
          ? (series[index - 1] +
              series[index - 2] +
              series[index - 3] +
              series[index - 4]) /
            4
          : null;
      const week = weeks[index];
      rows.push({
        week_start: isoDate(week),
        speciality_slug: speciality,
        y: series[index],
        lag_1_week: lag1,
        lag_2_week: lag2,
        lag_4_week: lag4,
        rolling_mean_4_week: rolling,
        week_of_year: weekOfYear(week),
        month: monthOf(week),
      });
    }
  }

  return {
    rows,
    dropped,
    realAppointments,
    syntheticAppointments,
    nWeeks: weeks.length,
    nSpecialities: specialities.size,
  };
}

async function main(): Promise<void> {
  const args = parseArgs();
  const version = args.get('--version') ?? 'v0.1.0';
  const out = resolve(
    process.cwd(),
    args.get('--out') ?? `../ml/registry/demand-${version}.csv`,
  );
  const includeSynthetic = args.has('--include-synthetic');
  const allowPartial = args.has('--allow-partial-consent');

  await mongoose.connect(mongoUri(args.get('--db')));
  const db = mongoose.connection.db as mongo.Db;

  const granted = await loadGrantedMlConsentUserIds(db);
  const docs = (await db
    .collection('appointments')
    .find({}, { projection: PROJECTION })
    .toArray()) as unknown as RawDemandAppointment[];
  const specialityLookup = await loadSpecialityLookup(db);

  const eligible = docs.filter((doc) => includeSynthetic || !doc.isSynthetic);
  if (eligible.length === 0) {
    console.error(
      'Sin citas elegibles: revisa que existan appointments y, si usas el seed, --include-synthetic.',
    );
    await mongoose.disconnect();
    process.exit(2);
  }

  const patients = new Set(eligible.map((doc) => String(doc.userId)));
  const consented = [...patients].filter((id) => granted.has(id)).length;
  const consentCoverage = patients.size === 0 ? 0 : consented / patients.size;

  // Gate G2: misma cobertura mínima que el track de no-show.
  if (consentCoverage < MIN_CONSENT_COVERAGE && !allowPartial) {
    console.error(
      `Gate G2: cobertura de consentimiento ${(consentCoverage * 100).toFixed(2)}% ` +
        `< ${MIN_CONSENT_COVERAGE * 100}%. No se genera dataset.`,
    );
    await mongoose.disconnect();
    process.exit(2);
  }

  const result = buildDemandRows(
    docs,
    granted,
    specialityLookup,
    includeSynthetic,
  );
  if (result.rows.length === 0) {
    console.error(
      'Dataset vacío: revisa consentimiento, especialidades de doctores y fechas de slot.',
    );
    await mongoose.disconnect();
    process.exit(2);
  }

  const csv = toCsv(result.rows);
  mkdirSync(dirname(out), { recursive: true });
  writeFileSync(out, csv, 'utf8');

  const source: DemandManifest['source'] =
    result.syntheticAppointments === 0
      ? 'mongo'
      : result.realAppointments === 0
        ? 'synthetic'
        : 'mixed';

  const manifest: DemandManifest = {
    version,
    sha256: sha256Hex(csv),
    target: 'weekly_appointment_count_per_speciality',
    nRows: result.rows.length,
    nWeeks: result.nWeeks,
    nSpecialities: result.nSpecialities,
    createdAt: new Date().toISOString(),
    gitCommit: gitCommit(),
    source,
    includeSynthetic,
    consentFilter: true,
    consentCoverage,
    notes: [
      `appointments_reales=${result.realAppointments}`,
      `appointments_sinteticos=${result.syntheticAppointments}`,
      `descartados=${result.dropped}`,
      'agregacion semanal (lunes) por speciality_slug',
      'lags y rolling_mean_4_week usan solo semanas anteriores',
      'sin PHI: no se exportan userId, docId, nombres, emails ni texto libre',
    ],
  };

  // Manifiesto hermano: dos builds con --out distintos no se pisan.
  const manifestPath = `${out.replace(/\.csv$/i, '')}.manifest.json`;
  writeFileSync(manifestPath, `${JSON.stringify(manifest, null, 2)}\n`);

  console.log(
    `${version}: ${result.rows.length} filas, ${result.nWeeks} semanas, ` +
      `${result.nSpecialities} especialidades, source=${source}, ` +
      `consent=${(consentCoverage * 100).toFixed(2)}%, ` +
      `sha256=${manifest.sha256.slice(0, 12)}…`,
  );
  console.log(`Escrito en ${out}`);

  await mongoose.disconnect();
}

main().catch(async (error) => {
  console.error(error);
  await mongoose.disconnect().catch(() => undefined);
  process.exit(1);
});
