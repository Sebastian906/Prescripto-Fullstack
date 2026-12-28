import { existsSync } from 'node:fs';
import { resolve } from 'node:path';

export function resolveBackendRoot(): string {
  // src/ml y dist/ml → backend/
  return resolve(__dirname, '../..');
}

export function resolveMlRoot(): string {
  if (process.env.ML_DIR) return resolve(process.env.ML_DIR);
  const fromCwd = resolve(process.cwd(), '../ml');
  return existsSync(fromCwd) ? fromCwd : resolve(__dirname, '../../../ml');
}
