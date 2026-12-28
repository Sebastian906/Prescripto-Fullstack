import { mkdirSync, writeFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { spawnSync } from 'node:child_process';
import { parseArgs } from '../src/ml-serving/cli';

interface CheckResult {
  name: string;
  command: string;
  passed: boolean;
  exitCode: number | null;
}

const pnpm = process.platform === 'win32' ? 'pnpm.cmd' : 'pnpm';

const CHECKS: Array<{ name: string; args: string[] }> = [
  {
    name: 'lint',
    args: ['exec', 'eslint', '{src,apps,libs,test}/**/*.ts'],
  },
  {
    name: 'prettier',
    args: [
      'exec',
      'prettier',
      '--check',
      '--end-of-line',
      'auto',
      'src/**/*.ts',
      'scripts/check-ml-gates.ts',
      'scripts/attest-ml-g5.ts',
    ],
  },
  { name: 'jest', args: ['exec', 'jest', '--runInBand', 'src/tests'] },
  { name: 'build', args: ['build'] },
];

function runPnpm(args: string[]): number | null {
  const spec =
    process.platform === 'win32'
      ? {
          command: process.env.ComSpec ?? 'cmd.exe',
          args: ['/d', '/s', '/c', pnpm.replace(/\.(cmd|bat)$/i, ''), ...args],
        }
      : { command: pnpm, args };
  const result = spawnSync(spec.command, spec.args, {
    cwd: process.cwd(),
    stdio: 'inherit',
    env: { ...process.env, FORCE_COLOR: '0' },
    windowsHide: true,
  });
  return result.status;
}

function gitCommit(): string | null {
  const result = spawnSync('git', ['rev-parse', 'HEAD'], {
    cwd: process.cwd(),
    encoding: 'utf8',
  });
  return result.status === 0 ? result.stdout.trim() : null;
}

function main(): void {
  const args = parseArgs();
  const out = resolve(
    process.cwd(),
    args.get('--out') ?? '../ml/registry/g5-attestation.json',
  );
  const checks: CheckResult[] = [];
  for (const check of CHECKS) {
    console.log(`\n[g5-attest] ${check.name}: pnpm ${check.args.join(' ')}`);
    const exitCode = runPnpm(check.args);
    checks.push({
      name: check.name,
      command: `pnpm ${check.args.join(' ')}`,
      passed: exitCode === 0,
      exitCode,
    });
  }

  const failed = checks.filter((check) => !check.passed);
  const attestation = {
    generatedAt: new Date().toISOString(),
    commit: gitCommit(),
    passed: failed.length === 0,
    checks,
  };
  mkdirSync(dirname(out), { recursive: true });
  writeFileSync(out, `${JSON.stringify(attestation, null, 2)}\n`, 'utf8');
  console.log(`\n[g5-attest] escrito en ${out}`);
  if (failed.length) {
    console.error(
      `[g5-attest] fallaron: ${failed.map((check) => check.name).join(', ')}`,
    );
    process.exit(1);
  }
}

main();
