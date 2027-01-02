import { Test, TestingModule } from '@nestjs/testing';
import { INestApplication, ValidationPipe } from '@nestjs/common';
import request from 'supertest';
import { App } from 'supertest/types';
import { AppModule } from './../src/app.module';
import { ThrottlerExceptionFilter } from './../src/shared/throttler/throttler-exception.filter';

/**
 * Contrato HTTP global (e2e): replica el bootstrap de src/main.ts.
 * No escribe datos: solo peticiones que terminan en 4xx o lecturas públicas.
 * Requiere MongoDB accesible (mismo requisito que rate-limit.e2e-spec.ts).
 */
describe('HTTP contract (e2e)', () => {
  let app: INestApplication<App>;
  const allowedOrigin =
    process.env.CORS_ORIGINS?.split(',')[0]?.trim() || 'http://localhost:5173';

  beforeAll(async () => {
    const moduleFixture: TestingModule = await Test.createTestingModule({
      imports: [AppModule],
    }).compile();

    app = moduleFixture.createNestApplication({ rawBody: true });
    app.useGlobalPipes(
      new ValidationPipe({
        whitelist: true,
        forbidNonWhitelisted: true,
        transform: true,
        transformOptions: { enableImplicitConversion: true },
      }),
    );
    app.useGlobalFilters(new ThrottlerExceptionFilter());
    app.enableCors({
      origin: (origin: string | undefined, cb: (err: Error | null, ok?: boolean) => void) => {
        if (!origin) return cb(null, true);
        return cb(null, origin === allowedOrigin);
      },
      methods: ['GET', 'POST', 'PATCH', 'PUT', 'DELETE', 'OPTIONS'],
      allowedHeaders: [
        'Content-Type',
        'Authorization',
        'token',
        'atoken',
        'dtoken',
        'stripe-signature',
      ],
      exposedHeaders: ['X-Request-Id', 'Retry-After'],
    });
    await app.init();
  });

  afterAll(async () => {
    await app.close();
  });

  it('GET /api/health -> 200 {status:"ok"} y propaga X-Request-Id', async () => {
    const res = await request(app.getHttpServer())
      .get('/api/health')
      .set('x-request-id', 'contract-fixed-123')
      .expect(200);

    expect(res.body).toEqual({ status: 'ok' });
    expect(res.headers['x-request-id']).toBe('contract-fixed-123');
  });

  it('sin token -> 401 con forma {statusCode,message,requestId} y header X-Request-Id', async () => {
    const res = await request(app.getHttpServer())
      .get('/api/appointments/user-appointments')
      .expect(401);

    expect(res.body.statusCode).toBe(401);
    expect(res.body.message).toBeDefined();
    expect(typeof res.body.requestId).toBe('string');
    expect(res.headers['x-request-id']).toBe(res.body.requestId);
  });

  it('headers de guard cruzados: dtoken en ruta de paciente y token en ruta admin -> 401', async () => {
    await request(app.getHttpServer())
      .get('/api/appointments/user-appointments')
      .set('dtoken', 'garbage')
      .expect(401);

    await request(app.getHttpServer())
      .get('/api/admin/all-doctors')
      .set('token', 'garbage')
      .expect(401);
  });

  it('ValidationPipe global: campo no permitido -> 400 (forbidNonWhitelisted)', async () => {
    const res = await request(app.getHttpServer())
      .post('/api/auth/register')
      .send({
        name: 'Contract Test',
        email: 'contract@example.com',
        password: 'Contract1234!',
        hacker: true,
      })
      .expect(400);

    const msg = JSON.stringify(res.body.message);
    expect(msg).toContain('hacker');
    expect(msg.toLowerCase()).toContain('should not exist');
  });

  it('ValidationPipe global: email inválido / password corta -> 400 sin tocar la BD', async () => {
    await request(app.getHttpServer())
      .post('/api/auth/register')
      .send({ name: 'X', email: 'no-es-email', password: '123' })
      .expect(400);
  });

  it('ruta inexistente -> 404 con requestId en el body', async () => {
    const res = await request(app.getHttpServer())
      .get('/api/definitely-not-a-route')
      .expect(404);

    expect(res.body.statusCode).toBe(404);
    expect(typeof res.body.requestId).toBe('string');
  });

  it('CORS: preflight desde origen permitido devuelve ACAO y expone X-Request-Id', async () => {
    const preflight = await request(app.getHttpServer())
      .options('/api/auth/login')
      .set('Origin', allowedOrigin)
      .set('Access-Control-Request-Method', 'POST')
      .set('Access-Control-Request-Headers', 'content-type,token');
    expect([200, 204]).toContain(preflight.status);
    expect(preflight.headers['access-control-allow-origin']).toBe(allowedOrigin);

    const get = await request(app.getHttpServer())
      .get('/api/health')
      .set('Origin', allowedOrigin)
      .expect(200);
    expect(get.headers['access-control-allow-origin']).toBe(allowedOrigin);
    expect(String(get.headers['access-control-expose-headers'])).toContain('X-Request-Id');
    expect(String(get.headers['access-control-expose-headers'])).toContain('Retry-After');
  });

  it('CORS: origen no listado no recibe ACAO', async () => {
    const res = await request(app.getHttpServer())
      .options('/api/auth/login')
      .set('Origin', 'http://evil.example')
      .set('Access-Control-Request-Method', 'POST');
    expect(res.headers['access-control-allow-origin']).toBeUndefined();
  });

  it('GET /api/doctors/list es público -> 200 {success:true, doctors:[]}', async () => {
    const res = await request(app.getHttpServer())
      .get('/api/doctors/list')
      .expect(200);
    expect(res.body.success).toBe(true);
    expect(Array.isArray(res.body.doctors)).toBe(true);
  });
});
