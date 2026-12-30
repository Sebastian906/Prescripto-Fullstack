import {
  CallHandler,
  ExecutionContext,
  Injectable,
  Logger,
  NestInterceptor,
} from '@nestjs/common';
import { Observable, tap, catchError, throwError } from 'rxjs';
import { Request, Response } from 'express';
import type { RequestWithId } from '../middleware/request-id.middleware';
import { MetricsService } from '../metrics/metrics.service';
import { isMongoError } from '../metrics/mongo-error.util';

const SUGGEST_ROUTE = '/api/scheduling/suggest-slot';

@Injectable()
export class LoggingInterceptor implements NestInterceptor {
  private readonly logger = new Logger('HTTP');

  constructor(private readonly metrics: MetricsService) {}

  intercept(context: ExecutionContext, next: CallHandler): Observable<unknown> {
    const req = context.switchToHttp().getRequest<RequestWithId & Request>();
    const res = context.switchToHttp().getResponse<Response>();
    const requestId = req.requestId ?? 'unknown';
    const method = req.method;
    const path = req.path; // Express pathname: never carries a query string.
    const route =
      (req.route as { path?: string } | undefined)?.path ?? 'unmatched';
    const started = Date.now();

    // Redacted by construction: only these five fields leave the process.
    // Never body, headers, query string or token values.
    const finish = (status: number, err?: unknown) => {
      const ms = Date.now() - started;
      this.logger.log(
        JSON.stringify({
          method,
          path,
          status,
          ms,
          requestId,
        }),
      );
      const labels = { method, route, status: String(status) };
      this.metrics.httpRequests.inc(labels);
      this.metrics.httpDuration.observe(labels, ms / 1000);
      if (method === 'POST' && route === SUGGEST_ROUTE) {
        this.metrics.suggestLatency.observe(
          { status: String(status) },
          ms / 1000,
        );
      }
      if (err && isMongoError(err)) {
        this.metrics.mongoErrors.inc({ source: 'query' });
      }
    };
    return next.handle().pipe(
      tap(() => finish(res.statusCode ?? 200)),
      catchError((err) => {
        finish((err?.status as number) ?? 500, err);
        return throwError(() => err);
      }),
    );
  }
}
