import {
  ConflictException,
  ForbiddenException,
  Injectable,
  Logger,
  NotFoundException,
  OnModuleDestroy,
} from '@nestjs/common';
import { spawn } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { existsSync, unlinkSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { AuditService } from '../audit/audit.service';
import { resolveBackendRoot, resolveMlRoot } from './ml-paths';

export const ML_TASKS = [
  'gates',
  'seed',
  'dataset',
  'demand_dataset',
  'benchmark',
  'demand_report',
] as const;
export type MlTaskId = (typeof ML_TASKS)[number];

export type MlJobStatus =
  | 'running'
  | 'succeeded'
  | 'failed'
  | 'cancelled'
  | 'blocked';

export interface MlJob {
  id: string;
  task: MlTaskId;
  status: MlJobStatus;
  startedAt: string;
  finishedAt: string | null;
  exitCode: number | null;
  lines: string[];
}

export interface MlTaskState {
  id: MlTaskId;
  enabled: boolean;
  /** Env var que debe valer 'true' cuando está deshabilitada; null si está habilitada. */
  reason: string | null;
  writesArtifacts: boolean;
}

interface JobStep {
  command: string;
  args: string[];
  cwd: string;
  /** Ruta temporal donde guardar stdout (evidencia de gates para el benchmark). */
  captureTo?: (jobId: string) => string;
}

interface TaskSpec {
  gate?: 'seed' | 'write';
  writesArtifacts: boolean;
  steps: (jobId: string) => JobStep[];
}

const MAX_LINES = 120;
const MAX_LINE_LENGTH = 400;
const MAX_JOBS = 20;
const TASK_TIMEOUT_MS: Record<MlTaskId, number> = {
  gates: 2 * 60 * 1000,
  seed: 10 * 60 * 1000,
  dataset: 15 * 60 * 1000,
  demand_dataset: 15 * 60 * 1000,
  benchmark: 30 * 60 * 1000,
  demand_report: 30 * 60 * 1000,
};

@Injectable()
export class MlJobsService implements OnModuleDestroy {
  private readonly logger = new Logger(MlJobsService.name);
  private readonly jobs = new Map<string, MlJob>();
  private readonly order: string[] = [];
  private active: {
    id: string;
    child: ReturnType<typeof spawn>;
    timer: NodeJS.Timeout;
  } | null = null;

  constructor(private readonly audit: AuditService) {}

  listTasks(): MlTaskState[] {
    return ML_TASKS.map((id) => {
      const spec = this.taskSpec(id);
      let reason: string | null = null;
      if (spec.gate === 'seed' && process.env.ML_SEED_ALLOW !== 'true') {
        reason = 'ML_SEED_ALLOW';
      }
      if (spec.gate === 'write' && process.env.ML_JOBS_ALLOW_WRITE !== 'true') {
        reason = 'ML_JOBS_ALLOW_WRITE';
      }
      return {
        id,
        enabled: reason === null,
        reason,
        writesArtifacts: spec.writesArtifacts,
      };
    });
  }

  listJobs(): MlJob[] {
    return [...this.order]
      .reverse()
      .map((id) => this.snapshot(this.jobs.get(id)!));
  }

  getJob(id: string): MlJob {
    const job = this.jobs.get(id);
    if (!job) throw new NotFoundException('ML job not found');
    return this.snapshot(job);
  }

  start(task: MlTaskId): MlJob {
    const state = this.listTasks().find((t) => t.id === task);
    if (!state?.enabled) {
      throw new ForbiddenException(
        `Task ${task} disabled: set ${state?.reason ?? 'required flag'}=true`,
      );
    }
    if (this.active) {
      throw new ConflictException('An ML job is already running');
    }

    const id = randomUUID();
    const job: MlJob = {
      id,
      task,
      status: 'running',
      startedAt: new Date().toISOString(),
      finishedAt: null,
      exitCode: null,
      lines: [],
    };
    this.jobs.set(id, job);
    this.order.push(id);
    this.trimJobs();

    this.runStep(job, this.taskSpec(task).steps(id), 0);

    void this.audit
      .record({
        actorId: 'admin',
        role: 'admin',
        action: 'ml.job.start',
        entityId: id,
        meta: { task },
      })
      .catch((error: Error) =>
        this.logger.warn(`audit ml.job.start failed: ${error.message}`),
      );

    return this.snapshot(job);
  }

  cancel(id: string): MlJob {
    const job = this.jobs.get(id);
    if (!job) throw new NotFoundException('ML job not found');
    if (job.status !== 'running' || this.active?.id !== id) {
      return this.snapshot(job);
    }
    const child = this.active.child;
    this.appendLine(job, '[cancel] cancelled by admin');
    this.finish(job, 'cancelled', null);
    this.killTree(child);
    return this.snapshot(job);
  }

  onModuleDestroy(): void {
    if (!this.active) return;
    clearTimeout(this.active.timer);
    this.killTree(this.active.child);
    this.active = null;
  }

  private runStep(job: MlJob, steps: JobStep[], index: number): void {
    const step = steps[index];
    if (!step) {
      this.finish(job, 'succeeded', 0);
      return;
    }
    const timeoutMs =
      Number(process.env.ML_JOB_TIMEOUT_MS) || TASK_TIMEOUT_MS[job.task];
    const { command, args } = this.platformSpec(step);
    const child = spawn(command, args, {
      cwd: step.cwd,
      env: { ...process.env, FORCE_COLOR: '0' },
      windowsHide: true,
      shell: false,
      detached: process.platform !== 'win32',
    });
    const timer = setTimeout(() => {
      this.appendLine(
        job,
        `[timeout] step exceeded ${Math.round(timeoutMs / 1000)}s`,
      );
      this.killTree(child);
    }, timeoutMs);
    this.active = { id: job.id, child, timer };

    let captured = '';
    child.stdout.on('data', (chunk: Buffer) => {
      const text = chunk.toString('utf8');
      if (step.captureTo) captured += text;
      else this.appendOutput(job, text);
    });
    child.stderr.on('data', (chunk: Buffer) =>
      this.appendOutput(job, chunk.toString('utf8')),
    );

    child.on('error', (error) => {
      this.appendLine(job, `[spawn error] ${error.message}`);
      this.finish(job, 'failed', null);
    });

    child.on('close', (code) => {
      if (job.status !== 'running' || this.active?.id !== job.id) return;
      clearTimeout(timer);
      this.active = null;
      if (step.captureTo) {
        this.appendOutput(job, captured);
        const target = step.captureTo(job.id);
        const start = captured.indexOf('{');
        const end = captured.lastIndexOf('}');
        const json =
          start >= 0 && end > start ? captured.slice(start, end + 1) : captured;
        try {
          writeFileSync(target, json, 'utf8');
        } catch (error) {
          this.appendLine(
            job,
            `[capture error] ${(error as Error).message}`,
          );
          this.finish(job, 'failed', null);
          return;
        }
      }
      if (code !== 0) {
        if (code === 2 && job.task === 'gates') {
          this.appendLine(job, '[blocked] readiness gates are blocked');
          this.finish(job, 'blocked', code);
          return;
        }
        if (code === 2 && job.task === 'benchmark') {
          this.appendLine(
            job,
            '[blocked] readiness gates are blocked; resolve them before running the benchmark',
          );
        }
        this.finish(job, 'failed', code ?? null);
        return;
      }
      this.runStep(job, steps, index + 1);
    });
  }

  private taskSpec(task: MlTaskId): TaskSpec {
    const backend = resolveBackendRoot();
    const ml = resolveMlRoot();
    const pnpm = process.platform === 'win32' ? 'pnpm.cmd' : 'pnpm';
    const python = this.pythonCommand(ml);
    const gatesArtifact = (jobId: string) =>
      join(tmpdir(), `prescripto-ml-gates-${jobId}.json`);

    switch (task) {
      case 'gates':
        return {
          writesArtifacts: false,
          steps: () => [
            { command: pnpm, args: ['ml:gates', '--json'], cwd: backend },
          ],
        };
      case 'seed':
        return {
          gate: 'seed',
          writesArtifacts: false,
          steps: () => [{ command: pnpm, args: ['ml:seed'], cwd: backend }],
        };
      case 'dataset':
        return {
          gate: 'write',
          writesArtifacts: true,
          steps: () => [{ command: pnpm, args: ['ml:dataset'], cwd: backend }],
        };
      case 'demand_dataset':
        return {
          gate: 'write',
          writesArtifacts: true,
          steps: () => [
            {
              command: pnpm,
              args: [
                'exec',
                'ts-node',
                '--transpile-only',
                'src/ml-serving/dataset/build-demand-dataset.ts',
                '--out',
                join(ml, 'registry', 'demand-seed.csv'),
              ],
              cwd: backend,
            },
          ],
        };
      case 'benchmark':
        return {
          gate: 'write',
          writesArtifacts: true,
          steps: (jobId) => {
            const gatesFile = gatesArtifact(jobId);
            return [
              {
                command: pnpm,
                args: ['ml:gates', '--json'],
                cwd: backend,
                captureTo: () => gatesFile,
              },
              {
                command: python,
                args: [
                  'pipeline/04_benchmark.py',
                  '--dataset',
                  join(ml, 'registry', 'dataset-v0.1.0.jsonl'),
                  '--version',
                  'v0.1.0',
                  '--gates',
                  gatesFile,
                ],
                cwd: ml,
              },
            ];
          },
        };
      case 'demand_report':
        return {
          gate: 'write',
          writesArtifacts: true,
          steps: () => [
            {
              command: python,
              args: [
                'pipeline/05_demand_regression.py',
                '--input',
                join(ml, 'registry', 'demand-seed.csv'),
                '--output-report',
                join(ml, 'reports', 'demand_regression_report.md'),
              ],
              cwd: ml,
            },
          ],
        };
    }
  }

  private pythonCommand(mlRoot: string): string {
    if (process.env.ML_PYTHON) return process.env.ML_PYTHON;
    const venv =
      process.platform === 'win32'
        ? join(mlRoot, '.venv', 'Scripts', 'python.exe')
        : join(mlRoot, '.venv', 'bin', 'python');
    if (existsSync(venv)) return venv;
    return process.platform === 'win32' ? 'python' : 'python3';
  }

  private platformSpec(step: JobStep): { command: string; args: string[] } {
    if (process.platform !== 'win32') {
      return { command: step.command, args: step.args };
    }
    // Windows + Node moderno rechaza spawn de .cmd con shell:false (EINVAL).
    // Los args son siempre allowlist fija, nunca input del cliente.
    if (/\.(cmd|bat)$/i.test(step.command)) {
      return {
        command: process.env.ComSpec ?? 'cmd.exe',
        args: [
          '/d',
          '/s',
          '/c',
          step.command.replace(/\.(cmd|bat)$/i, ''),
          ...step.args,
        ],
      };
    }
    return { command: step.command, args: step.args };
  }

  private finish(job: MlJob, status: MlJobStatus, exitCode: number | null): void {
    if (job.status !== 'running') return;
    job.status = status;
    job.exitCode = exitCode;
    job.finishedAt = new Date().toISOString();
    if (this.active?.id === job.id) {
      clearTimeout(this.active.timer);
      this.active = null;
    }
    this.cleanupCapture(job.id);
    void this.audit
      .record({
        actorId: 'admin',
        role: 'admin',
        action: 'ml.job.finish',
        entityId: job.id,
        meta: { task: job.task, status, exitCode },
      })
      .catch((error: Error) =>
        this.logger.warn(`audit ml.job.finish failed: ${error.message}`),
      );
  }

  private cleanupCapture(jobId: string): void {
    const file = join(tmpdir(), `prescripto-ml-gates-${jobId}.json`);
    try {
      if (existsSync(file)) unlinkSync(file);
    } catch {
      // ponytail: limpieza de temporal best-effort
    }
  }

  private trimJobs(): void {
    while (this.order.length > MAX_JOBS) {
      const oldest = this.order.shift();
      if (oldest && oldest !== this.active?.id) {
        this.jobs.delete(oldest);
        this.cleanupCapture(oldest);
      }
    }
  }

  private appendOutput(job: MlJob, chunk: string): void {
    const clean = chunk.replace(/\u001b\[[0-9;]*m/g, '');
    for (const raw of clean.split(/\r?\n/)) {
      if (raw.trim()) this.appendLine(job, raw);
    }
  }

  private appendLine(job: MlJob, line: string): void {
    const text =
      line.length > MAX_LINE_LENGTH
        ? `${line.slice(0, MAX_LINE_LENGTH)}…`
        : line;
    job.lines.push(text);
    if (job.lines.length > MAX_LINES) {
      job.lines.splice(0, job.lines.length - MAX_LINES);
    }
  }

  private snapshot(job: MlJob): MlJob {
    return { ...job, lines: [...job.lines] };
  }

  private killTree(child: ReturnType<typeof spawn>): void {
    if (process.platform === 'win32' && child.pid) {
      spawn('taskkill', ['/pid', String(child.pid), '/T', '/F'], {
        windowsHide: true,
        stdio: 'ignore',
      });
      return;
    }
    if (child.pid) {
      try {
        process.kill(-child.pid, 'SIGTERM');
        return;
      } catch {
        // fallback abajo
      }
    }
    child.kill('SIGTERM');
  }
}
