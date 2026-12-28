import { Injectable, Logger } from '@nestjs/common';
import { InjectConnection } from '@nestjs/mongoose';
import { existsSync } from 'node:fs';
import { readdir, readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { resolveMlRoot } from './ml-paths';
import { Connection, mongo } from 'mongoose';
import {
  demandSeriesToCsv,
  parseDemandSeriesCsv,
} from './demand-series.parser';
import type { DemandSeries } from './demand-series.parser';
import { parseDemandReport } from './demand-report.parser';
import type { DemandReport } from './demand-report.parser';
import { computeReadiness } from './readiness';
import type { Readiness } from './readiness';

type Raw = Record<string, any>;

export interface BenchmarkModelSummary {
  name: string;
  role: 'serving' | 'baseline' | 'challenger';
  auc: number | null;
  precision: number | null;
  recall: number | null;
  f1: number | null;
  prAuc: number | null;
  brier: number | null;
  threshold: number | null;
  cvAucMean: number | null;
  cvAucStd: number | null;
  deltaAuc: number | null;
  calibrationOk: boolean | null;
}

export interface BenchmarkSummary {
  version: string | null;
  generatedAt: string | null;
  conclusive: boolean;
  dataset: {
    version: string | null;
    sha256: string | null;
    nRows: number | null;
    labelRate: number | null;
    source: string | null;
    consentCoverage: number | null;
    gatesGreen: boolean;
    volumeOk: boolean;
    createdAt: string | null;
  };
  split: {
    train: number | null;
    validation: number | null;
    holdout: number | null;
  };
  featureCount: number | null;
  cvStrategy: string | null;
  cvFolds: number | null;
  models: BenchmarkModelSummary[];
  decision: {
    keepLogistic: boolean;
    challenger: string | null;
    deltaAuc: number | null;
    rule: string | null;
  };
  limitations: string[];
  versions: Record<string, string>;
}

export interface DemandSummary {
  manifest: {
    version: string | null;
    nRows: number | null;
    nWeeks: number | null;
    nSpecialities: number | null;
    source: string | null;
    createdAt: string | null;
    consentCoverage: number | null;
    sha256: string | null;
  } | null;
  report: (DemandReport & { file: string; stale: boolean | null }) | null;
  series: DemandSeries | null;
}

export interface MlOverview {
  generatedAt: string;
  live: Readiness | null;
  benchmark: BenchmarkSummary | null;
  demand: DemandSummary | null;
}

const numOrNull = (value: unknown): number | null =>
  typeof value === 'number' && Number.isFinite(value) ? value : null;

const strOrNull = (value: unknown): string | null =>
  typeof value === 'string' ? value : null;

const toStringArray = (value: unknown): string[] =>
  Array.isArray(value)
    ? value.filter((item): item is string => typeof item === 'string')
    : [];

@Injectable()
export class MlService {
  private readonly logger = new Logger(MlService.name);

  constructor(@InjectConnection() private readonly connection: Connection) {}

  async getOverview(): Promise<MlOverview> {
    const root = resolveMlRoot();
    const db = this.connection.db;
    const [live, benchmark, demand] = await Promise.all([
      db ? this.readLive(db) : Promise.resolve(null),
      this.readBenchmark(root),
      this.readDemand(root),
    ]);
    return {
      generatedAt: new Date().toISOString(),
      live,
      benchmark,
      demand,
    };
  }

  async getDemandSeriesCsv(): Promise<string | null> {
    const series = await this.readDemandSeries(resolveMlRoot());
    return series ? demandSeriesToCsv(series) : null;
  }

  private async readLive(db: mongo.Db): Promise<Readiness | null> {
    try {
      return await computeReadiness(db);
    } catch (error) {
      this.logger.warn(`ML readiness failed: ${(error as Error).message}`);
      return null;
    }
  }

  private async findLatest(
    dir: string,
    prefix: string,
    suffix: string,
  ): Promise<string | null> {
    try {
      const files = (await readdir(dir))
        .filter((file) => file.startsWith(prefix) && file.endsWith(suffix))
        // Numérico: v0.10.0 debe ir después de v0.9.0.
        .sort((a, b) => a.localeCompare(b, undefined, { numeric: true }));
      return files.length ? join(dir, files[files.length - 1]) : null;
    } catch {
      return null;
    }
  }

  private async readJson<T>(path: string | null): Promise<T | null> {
    if (!path) return null;
    try {
      return JSON.parse(await readFile(path, 'utf8')) as T;
    } catch (error) {
      this.logger.warn(`No se pudo leer ${path}: ${(error as Error).message}`);
      return null;
    }
  }

  private async readBenchmark(root: string): Promise<BenchmarkSummary | null> {
    const registry = join(root, 'registry');
    const raw = await this.readJson<Raw>(
      await this.findLatest(registry, 'benchmark-', '.json'),
    );
    if (!raw) return null;

    const manifest = await this.readJson<Raw>(
      await this.findLatest(registry, 'dataset-', '.manifest.json'),
    );

    const models: BenchmarkModelSummary[] = Object.entries(
      (raw.models ?? {}) as Raw,
    ).map(([name, value]) => {
      const model = (value ?? {}) as Raw;
      const holdout = (model.holdout ?? {}) as Raw;
      const cv = (model.cv ?? {}) as Raw;
      return {
        name,
        role:
          name === 'logistic'
            ? 'serving'
            : name === 'dummy'
              ? 'baseline'
              : 'challenger',
        auc: numOrNull(holdout.auc),
        precision: numOrNull(holdout.precision),
        recall: numOrNull(holdout.recall),
        f1: numOrNull(holdout.f1),
        prAuc: numOrNull(holdout.prAuc),
        brier: numOrNull(holdout.brier),
        threshold: numOrNull(holdout.threshold),
        cvAucMean: numOrNull(cv.aucMean),
        cvAucStd: numOrNull(cv.aucStd),
        deltaAuc: numOrNull(model.delta_auc),
        calibrationOk:
          typeof model.calibration_ok === 'boolean'
            ? model.calibration_ok
            : null,
      };
    });

    const dataset = (raw.dataset ?? {}) as Raw;
    const split = (raw.split ?? {}) as Raw;
    const decision = (raw.decision ?? {}) as Raw;
    const crossValidation = (raw.crossValidation ?? {}) as Raw;

    return {
      version: strOrNull(raw.benchmark),
      generatedAt: strOrNull(raw.generatedAt),
      conclusive: raw.conclusive === true,
      dataset: {
        version: strOrNull(dataset.version),
        sha256: strOrNull(dataset.sha256),
        nRows: numOrNull(dataset.nRows),
        labelRate: numOrNull(dataset.labelRate),
        source: strOrNull(dataset.source),
        consentCoverage: numOrNull(dataset.consentCoverage),
        gatesGreen: dataset.gatesGreen === true,
        volumeOk: dataset.volumeOk === true,
        createdAt: strOrNull(manifest?.createdAt),
      },
      split: {
        train: numOrNull(split.train),
        validation: numOrNull(split.validation),
        holdout: numOrNull(split.holdout),
      },
      featureCount: numOrNull((raw.features as Raw | undefined)?.count),
      cvStrategy: strOrNull(crossValidation.strategy),
      cvFolds: numOrNull(crossValidation.folds),
      models,
      decision: {
        keepLogistic: decision.keep_logistic === true,
        challenger: strOrNull(decision.challenger),
        deltaAuc: numOrNull(decision.delta_auc),
        rule: strOrNull(decision.rule),
      },
      limitations: toStringArray(raw.limitations),
      versions:
        raw.versions && typeof raw.versions === 'object'
          ? (raw.versions as Record<string, string>)
          : {},
    };
  }

  private async readDemand(root: string): Promise<DemandSummary | null> {
    const manifest = await this.readJson<Raw>(
      join(root, 'registry', 'demand-seed.manifest.json'),
    );
    const series = await this.readDemandSeries(root);

    let report: DemandReport | null = null;
    const reportPath = join(root, 'reports', 'demand_regression_report.md');
    if (existsSync(reportPath)) {
      try {
        report = parseDemandReport(await readFile(reportPath, 'utf8'));
      } catch (error) {
        this.logger.warn(
          `No se pudo leer ${reportPath}: ${(error as Error).message}`,
        );
      }
    }

    if (!manifest && !report && !series) return null;

    const manifestSha = manifest ? strOrNull(manifest.sha256) : null;
    const stale =
      report && report.inputSha256 && manifestSha
        ? report.inputSha256 !== manifestSha
        : null;

    return {
      manifest: manifest
        ? {
            version: strOrNull(manifest.version),
            nRows: numOrNull(manifest.nRows),
            nWeeks: numOrNull(manifest.nWeeks),
            nSpecialities: numOrNull(manifest.nSpecialities),
            source: strOrNull(manifest.source),
            createdAt: strOrNull(manifest.createdAt),
            consentCoverage: numOrNull(manifest.consentCoverage),
            sha256: manifestSha,
          }
        : null,
      report: report
        ? { ...report, file: 'reports/demand_regression_report.md', stale }
        : null,
      series,
    };
  }

  private async readDemandSeries(root: string): Promise<DemandSeries | null> {
    const path = join(root, 'registry', 'demand-seed.csv');
    if (!existsSync(path)) return null;
    try {
      const series = parseDemandSeriesCsv(await readFile(path, 'utf8'));
      return series.points.length ? series : null;
    } catch (error) {
      this.logger.warn(`No se pudo leer ${path}: ${(error as Error).message}`);
      return null;
    }
  }
}
