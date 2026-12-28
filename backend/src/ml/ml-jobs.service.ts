import {
  ConflictException,
  ForbiddenException,
  Injectable,
  Logger,
  NotFoundException,
  OnModuleDestroy,
  ServiceUnavailableException,
} from '@nestjs/common';
import { InjectConnection } from '@nestjs/mongoose';
import { spawn } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { existsSync, unlinkSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { Connection } from 'mongoose';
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

interface ActiveJob {
  id: string;
  child: ReturnType<typeof spawn>;
  timer: NodeJS.Timeout;
  cancelRequested: boolean;
  cancelReason: 'admin' | 'shutdown' | null;
  settled: Promise<void>;
  settle: () => void;
}

const MAX_LINES = 120;
const MAX_LINE_LENGTH = 400;
const MAX_JOBS = 20;
const ESC = String.fromCharCode(27);
const ANSI_COLOR_PATTERN = new RegExp(`${ESC}\\[[0-9;]*m`, 'g');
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
  private readonly pendingAudits = new Set<Promise<unknown>>();
  private active: ActiveJob | null = null;
  private starting: string | null = null;

  constructor(
    private readonly audit: AuditService,
    @InjectConnection() private readonly connection: Connection,
  ) {}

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

  async start(task: MlTaskId): Promise<MlJob> {
    const state = this.listTasks().find((t) => t.id === task);
    if (!state?.enabled) {
      throw new ForbiddenException(
        `Task ${task} disabled: set ${state?.reason ?? 'required flag'}=true`,
      );
    }
    if (this.active || this.starting) {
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
    this.starting = id;

    // La evidencia de inicio se persiste antes de lanzar el proceso.
    try {
      await this.recordAudit('ml.job.start', job);
    } catch (error) {
      this.starting = null;
      job.status = 'failed';
      job.finishedAt = new Date().toISOString();
      this.appendLine(
        job,
        `[audit error] no se pudo registrar el inicio: ${(error as Error).message}`,
      );
      throw new ServiceUnavailableException(
        'Could not record ML job start audit',
      );
    }
    this.starting = null;

    this.runStep(job, this.taskSpec(task).steps(id), 0);
    return this.snapshot(job);
  }

  async cancel(id: string): Promise<MlJob> {
    const job = this.jobs.get(id);
    if (!job) throw new NotFoundException('ML job not found');
    const active = this.active;
    if (job.status !== 'running' || active?.id !== id) {
      return this.snapshot(job);
    }
    if (active.cancelRequested) return this.snapshot(job);

    active.cancelRequested = true;
    active.cancelReason = 'admin';
    this.appendLine(job, '[cancel] cancelled by admin');
    try {
      await this.recordAudit('ml.job.cancel', job, { reason: 'admin' });
    } catch (error) {
      this.appendLine(
        job,
        `[audit error] no se pudo registrar la cancelacion: ${(error as Error).message}`,
      );
    }
    // El slot no se libera hasta que el proceso cierre (handleClose).
    if (this.active === active) this.killTree(active.child);
    return this.snapshot(job);
  }

  async onModuleDestroy(): Promise<void> {
    const active = this.active;
    if (active) {
      active.cancelRequested = true;
      active.cancelReason = 'shutdown';
      const job = this.jobs.get(active.id);
      if (job?.status === 'running') {
        this.appendLine(job, '[shutdown] backend stopping; cancelling job');
        try {
          await this.recordAudit('ml.job.cancel', job, { reason: 'shutdown' });
        } catch (error) {
          this.logger.warn(
            `audit ml.job.cancel(shutdown) failed: ${(error as Error).message}`,
          );
        }
      }
      clearTimeout(active.timer);
      if (this.active === active) this.killTree(active.child);
      await active.settled;
    }
    await Promise.all([...this.pendingAudits]);
  }

  private runStep(job: MlJob, steps: JobStep[], index: number): void {
    const step = steps[index];
    if (!step) {
      void this.finish(job, 'succeeded', 0);
      return;
    }
    const timeoutMs =
      Number(process.env.ML_JOB_TIMEOUT_MS) || TASK_TIMEOUT_MS[job.task];
    const { command, args } = this.platformSpec(step);
    let child: ReturnType<typeof spawn>;
    try {
      child = spawn(command, args, {
        cwd: step.cwd,
        env: { ...process.env, FORCE_COLOR: '0' },
        windowsHide: true,
        shell: false,
        detached: process.platform !== 'win32',
      });
    } catch (error) {
      this.appendLine(job, `[spawn error] ${(error as Error).message}`);
      void this.finish(job, 'failed', null);
      return;
    }
    let settle!: () => void;
    const settled = new Promise<void>((resolve) => {
      settle = resolve;
    });
    const timer = setTimeout(() => {
      if (job.status !== 'running' || this.active?.child !== child) return;
      this.appendLine(
        job,
        `[timeout] step exceeded ${Math.round(timeoutMs / 1000)}s`,
      );
      this.killTree(child);
    }, timeoutMs);
    const active: ActiveJob = {
      id: job.id,
      child,
      timer,
      cancelRequested: false,
      cancelReason: null,
      settled,
      settle,
    };
    this.active = active;

    let captured = '';
    child.stdout?.on('data', (chunk: Buffer) => {
      const text = chunk.toString('utf8');
      if (step.captureTo) captured += text;
      else this.appendOutput(job, text);
    });
    child.stderr?.on('data', (chunk: Buffer) =>
      this.appendOutput(job, chunk.toString('utf8')),
    );

    child.on('error', (error) => {
      void this.handleSpawnError(job, active, error);
    });

    child.on('close', (code) => {
      void this.handleClose(job, steps, index, step, active, code, captured);
    });
  }

  private async handleSpawnError(
    job: MlJob,
    active: ActiveJob,
    error: Error,
  ): Promise<void> {
    if (this.active !== active) {
      active.settle();
      return;
    }
    clearTimeout(active.timer);
    this.active = null;
    this.appendLine(job, `[spawn error] ${error.message}`);
    await this.finish(job, 'failed', null);
    active.settle();
  }

  private async handleClose(
    job: MlJob,
    steps: JobStep[],
    index: number,
    step: JobStep,
    active: ActiveJob,
    code: number | null,
    captured: string,
  ): Promise<void> {
    if (this.active !== active || job.status !== 'running') {
      active.settle();
      return;
    }
    clearTimeout(active.timer);
    this.active = null;

    if (active.cancelRequested) {
      await this.finish(job, 'cancelled', null, {
        reason: active.cancelReason ?? 'admin',
      });
      active.settle();
      return;
    }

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
        this.appendLine(job, `[capture error] ${(error as Error).message}`);
        await this.finish(job, 'failed', null);
        active.settle();
        return;
      }
    }
    if (code !== 0) {
      if (code === 2 && job.task === 'gates') {
        this.appendLine(job, '[blocked] readiness gates are blocked');
        await this.finish(job, 'blocked', code);
        active.settle();
        return;
      }
      if (code === 2 && job.task === 'dataset') {
        this.appendLine(
          job,
          '[blocked] readiness gates are blocked; resolve them before building the dataset',
        );
        await this.finish(job, 'blocked', code);
        active.settle();
        return;
      }
      if (code === 2 && job.task === 'benchmark') {
        this.appendLine(
          job,
          '[blocked] readiness gates are blocked; resolve them before running the benchmark',
        );
      }
      await this.finish(job, 'failed', code ?? null);
      active.settle();
      return;
    }
    this.runStep(job, steps, index + 1);
    active.settle();
  }

  private dbArgs(): string[] {
    return ['--db', this.connection.name || 'prescripto'];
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
            {
              command: pnpm,
              args: ['ml:gates', '--json', ...this.dbArgs()],
              cwd: backend,
            },
          ],
        };
      case 'seed':
        return {
          gate: 'seed',
          writesArtifacts: false,
          steps: () => [
            {
              command: pnpm,
              args: ['ml:seed', ...this.dbArgs()],
              cwd: backend,
            },
          ],
        };
      case 'dataset':
        return {
          gate: 'write',
          writesArtifacts: true,
          steps: () => [
            {
              command: pnpm,
              args: ['ml:gates', '--json', ...this.dbArgs()],
              cwd: backend,
            },
            {
              command: pnpm,
              args: [
                'ml:dataset',
                '--',
                '--out',
                join(ml, 'registry', 'dataset-v0.1.0.jsonl'),
                ...this.dbArgs(),
              ],
              cwd: backend,
            },
          ],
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
                ...this.dbArgs(),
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
                args: ['ml:gates', '--json', ...this.dbArgs()],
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

  private async recordAudit(
    action: string,
    job: MlJob,
    meta: Record<string, unknown> = {},
  ): Promise<void> {
    const task = this.audit
      .record({
        actorId: 'admin',
        role: 'admin',
        action,
        entityId: job.id,
        meta: { task: job.task, ...meta },
      })
      .then(() => undefined);
    this.pendingAudits.add(task);
    try {
      await task;
    } finally {
      this.pendingAudits.delete(task);
    }
  }

  private async finish(
    job: MlJob,
    status: MlJobStatus,
    exitCode: number | null,
    meta: Record<string, unknown> = {},
  ): Promise<void> {
    if (job.status !== 'running') return;
    job.status = status;
    job.exitCode = exitCode;
    job.finishedAt = new Date().toISOString();
    if (this.active?.id === job.id) {
      clearTimeout(this.active.timer);
      this.active = null;
    }
    this.cleanupCapture(job.id);
    try {
      await this.recordAudit('ml.job.finish', job, {
        status,
        exitCode,
        ...meta,
      });
    } catch (error) {
      this.logger.warn(
        `audit ml.job.finish failed: ${(error as Error).message}`,
      );
      this.appendLine(
        job,
        `[audit error] no se pudo registrar el cierre: ${(error as Error).message}`,
      );
    }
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
      if (oldest && oldest !== this.active?.id && oldest !== this.starting) {
        this.jobs.delete(oldest);
        this.cleanupCapture(oldest);
      }
    }
  }

  private appendOutput(job: MlJob, chunk: string): void {
    const clean = chunk.replace(ANSI_COLOR_PATTERN, '');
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
