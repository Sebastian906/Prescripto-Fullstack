import { existsSync, readFileSync } from 'node:fs';
import { join } from 'node:path';

export const G5_REQUIRED_CHECKS = [
  'lint',
  'prettier',
  'jest',
  'build',
] as const;

export type G5Status = 'PASA' | 'NO PASA' | 'DESCONOCIDO';

export interface G5Evaluation {
  status: G5Status;
  evidence: string;
}

interface G5Check {
  name: string;
  passed: boolean;
}

const DEFAULT_MAX_AGE_HOURS = 168;

function maxAgeMs(): number {
  const hours = Number(process.env.ML_G5_MAX_AGE_HOURS);
  return (
    (Number.isFinite(hours) && hours > 0 ? hours : DEFAULT_MAX_AGE_HOURS) *
    60 *
    60 *
    1000
  );
}

export function evaluateG5Attestation(
  raw: string,
  now: number = Date.now(),
): G5Evaluation {
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return { status: 'NO PASA', evidence: 'atestacion G5 invalida (JSON)' };
  }
  if (!parsed || typeof parsed !== 'object') {
    return { status: 'NO PASA', evidence: 'atestacion G5 invalida' };
  }
  const record = parsed as {
    checks?: unknown;
    generatedAt?: unknown;
    commit?: unknown;
  };
  if (!Array.isArray(record.checks)) {
    return { status: 'NO PASA', evidence: 'atestacion G5 sin checks' };
  }
  const checks: G5Check[] = record.checks
    .filter((item): item is Record<string, unknown> =>
      Boolean(item && typeof item === 'object'),
    )
    .map((item) => ({
      name: typeof item.name === 'string' ? item.name : '',
      passed: item.passed === true,
    }));

  const failed = G5_REQUIRED_CHECKS.filter((name) =>
    checks.some((check) => check.name === name && !check.passed),
  );
  if (failed.length) {
    return {
      status: 'NO PASA',
      evidence: `checks fallidos: ${failed.join(', ')}`,
    };
  }
  const missing = G5_REQUIRED_CHECKS.filter(
    (name) => !checks.some((check) => check.name === name && check.passed),
  );
  if (missing.length) {
    return {
      status: 'NO PASA',
      evidence: `checks faltantes: ${missing.join(', ')}`,
    };
  }

  const generatedAt =
    typeof record.generatedAt === 'string'
      ? Date.parse(record.generatedAt)
      : Number.NaN;
  if (!Number.isFinite(generatedAt)) {
    return {
      status: 'NO PASA',
      evidence: 'atestacion G5 sin generatedAt valido',
    };
  }
  if (generatedAt - now > 5 * 60 * 1000) {
    return { status: 'NO PASA', evidence: 'atestacion G5 con fecha futura' };
  }
  if (now - generatedAt > maxAgeMs()) {
    return { status: 'NO PASA', evidence: 'atestacion G5 vencida' };
  }

  const commit =
    typeof record.commit === 'string' && record.commit
      ? record.commit.slice(0, 12)
      : 'sin-commit';
  return {
    status: 'PASA',
    evidence: `lint+prettier+jest+build OK (${commit}, ${record.generatedAt as string})`,
  };
}

export function readG5Evidence(
  mlRoot: string,
  now: number = Date.now(),
): G5Evaluation {
  const path = join(mlRoot, 'registry', 'g5-attestation.json');
  if (!existsSync(path)) {
    return {
      status: 'DESCONOCIDO',
      evidence: 'sin atestacion G5 (genera con pnpm ml:g5:attest)',
    };
  }
  try {
    return evaluateG5Attestation(readFileSync(path, 'utf8'), now);
  } catch {
    return { status: 'NO PASA', evidence: 'no se pudo leer la atestacion G5' };
  }
}
