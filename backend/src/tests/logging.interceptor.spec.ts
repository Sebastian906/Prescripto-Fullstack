import { CallHandler, ExecutionContext, Logger } from '@nestjs/common';
import { lastValueFrom, of, throwError } from 'rxjs';
import { LoggingInterceptor } from 'src/shared/interceptors/logging.interceptor';
import { MetricsService } from 'src/shared/metrics/metrics.service';

type FakeReq = {
  method: string;
  path: string;
  requestId?: string;
  route?: { path?: string };
  headers?: Record<string, string>;
  body?: Record<string, unknown>;
  query?: Record<string, string>;
};

const ctxFor = (req: FakeReq, statusCode = 200): ExecutionContext =>
  ({
    switchToHttp: () => ({
      getRequest: () => req,
      getResponse: () => ({ statusCode }),
    }),
  }) as unknown as ExecutionContext;

const handlerOf = (value: unknown): CallHandler => ({
  handle: () => of(value),
});

describe('LoggingInterceptor (observability + redaction)', () => {
  let metrics: MetricsService;
  let interceptor: LoggingInterceptor;
  let logSpy: jest.SpyInstance;

  beforeEach(() => {
    metrics = new MetricsService();
    interceptor = new LoggingInterceptor(metrics);
    logSpy = jest
      .spyOn(Logger.prototype, 'log')
      .mockImplementation(() => undefined);
  });

  afterEach(() => logSpy.mockRestore());

  const req: FakeReq = {
    method: 'POST',
    path: '/api/auth/login',
    requestId: 'rid-1',
    route: { path: '/api/auth/login' },
    headers: {
      authorization: 'Bearer header-secret',
      token: 'token-secret',
      atoken: 'atoken-secret',
      cookie: 'cookie-secret',
    },
    body: { content: 'private-content', email: 'patient@example.com' },
    query: { token: 'query-secret' },
  };

  it('logs one JSON line with requestId/status/ms and no content, tokens or auth headers', async () => {
    await lastValueFrom(
      interceptor.intercept(ctxFor(req, 200), handlerOf({ ok: true })),
    );

    expect(logSpy).toHaveBeenCalledTimes(1);
    const line = String(logSpy.mock.calls[0][0]);
    expect(Object.keys(JSON.parse(line)).sort()).toEqual(
      ['method', 'ms', 'path', 'requestId', 'status'].sort(),
    );
    for (const leak of [
      'secret',
      'private-content',
      'patient@example.com',
      'Bearer',
    ]) {
      expect(line).not.toContain(leak);
    }
  });

  it('increments http_requests_total with the route template label', async () => {
    await lastValueFrom(
      interceptor.intercept(ctxFor(req, 200), handlerOf({ ok: true })),
    );
    const text = await metrics.render();
    expect(text).toContain(
      'http_requests_total{method="POST",route="/api/auth/login",status="200"} 1',
    );
  });

  it('aggregates two concrete paths on the same parameterized route template', async () => {
    const template = '/api/doctors/:docId';
    const first: FakeReq = {
      method: 'GET',
      path: '/api/doctors/507f1f77bcf86cd799439011',
      requestId: 'rid-a',
      route: { path: template },
    };
    const second: FakeReq = {
      method: 'GET',
      path: '/api/doctors/507f1f77bcf86cd799439012',
      requestId: 'rid-b',
      route: { path: template },
    };
    await lastValueFrom(
      interceptor.intercept(ctxFor(first, 200), handlerOf({ ok: true })),
    );
    await lastValueFrom(
      interceptor.intercept(ctxFor(second, 200), handlerOf({ ok: true })),
    );
    const text = await metrics.render();
    expect(text).toContain(
      'http_requests_total{method="GET",route="/api/doctors/:docId",status="200"} 2',
    );
    expect(text).not.toContain('507f1f77bcf86cd799439011');
    expect(text).not.toContain('507f1f77bcf86cd799439012');
  });

  it('records suggest_latency_seconds only for POST /api/scheduling/suggest-slot', async () => {
    const suggestReq: FakeReq = {
      method: 'POST',
      path: '/api/scheduling/suggest-slot',
      requestId: 'rid-2',
      route: { path: '/api/scheduling/suggest-slot' },
    };
    await lastValueFrom(
      interceptor.intercept(
        ctxFor(suggestReq, 200),
        handlerOf({ suggestions: [] }),
      ),
    );
    await lastValueFrom(
      interceptor.intercept(ctxFor(req, 200), handlerOf({ ok: true })),
    );
    const text = await metrics.render();
    expect(text).toContain('suggest_latency_seconds_count{status="200"} 1');
  });

  it('counts Mongo errors and 5xx status', async () => {
    const err = Object.assign(new Error('connection reset'), {
      name: 'MongoNetworkError',
      status: 500,
    });
    const failing: CallHandler = { handle: () => throwError(() => err) };
    await expect(
      lastValueFrom(interceptor.intercept(ctxFor(req, 500), failing)),
    ).rejects.toThrow('connection reset');
    const text = await metrics.render();
    expect(text).toContain('mongo_errors_total{source="query"} 1');
    expect(text).toContain(
      'http_requests_total{method="POST",route="/api/auth/login",status="500"} 1',
    );
  });

  it('does not count non-Mongo errors as mongo_errors', async () => {
    const err = Object.assign(new Error('boom'), { status: 500 });
    const failing: CallHandler = { handle: () => throwError(() => err) };
    await expect(
      lastValueFrom(interceptor.intercept(ctxFor(req, 500), failing)),
    ).rejects.toThrow('boom');
    const text = await metrics.render();
    expect(text).not.toContain('mongo_errors_total{');
  });
});
