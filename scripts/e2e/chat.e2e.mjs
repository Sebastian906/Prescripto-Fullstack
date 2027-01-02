/**
 * scripts/e2e/chat.e2e.mjs
 * Contrato del microservicio chat (HTTP + WS) usando tokens REALES del backend.
 * Uso: node scripts/e2e/chat.e2e.mjs
 * Env opcionales: E2E_CHAT_URL=http://localhost:4000  E2E_CHAT_WS=ws://localhost:4000
 *                 E2E_BASE_URL=http://localhost:3000  E2E_ALLOWED_ORIGIN (chat allowlist)
 *                 ADMIN_EMAIL/ADMIN_PASSWORD (fallback backend/.env)
 */
import { existsSync } from 'node:fs';

if (typeof WebSocket === 'undefined') {
  console.error(
    'chat.e2e.mjs requires global WebSocket (Node.js 22.4+). On Node 20.12-22.3 run with --experimental-websocket.',
  );
  process.exit(2);
}

const BASE = (process.env.E2E_BASE_URL ?? 'http://localhost:3000').replace(/\/$/, '');
const CHAT = (process.env.E2E_CHAT_URL ?? 'http://localhost:4000').replace(/\/$/, '');
const WS = (process.env.E2E_CHAT_WS ?? CHAT.replace(/^http/, 'ws')).replace(/\/$/, '');
if ((!process.env.ADMIN_EMAIL || !process.env.ADMIN_PASSWORD) && existsSync('backend/.env')) {
  process.loadEnvFile('backend/.env');
}
const ADMIN_EMAIL = process.env.ADMIN_EMAIL;
const ADMIN_PASSWORD = process.env.ADMIN_PASSWORD;
const ALLOWED_ORIGIN = process.env.E2E_ALLOWED_ORIGIN ?? 'http://localhost:5173';
const RUN = Date.now().toString(36);

const results = [];
let aborted = false;
const check = (c, m) => { if (!c) throw new Error(m); };
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function step(id, name, fn, { fatal = false } = {}) {
  if (aborted) { results.push({ id, name, status: 'SKIP' }); console.log(`SKIP ${id} ${name}`); return; }
  try { await fn(); results.push({ id, name, status: 'PASS' }); console.log(`PASS ${id} ${name}`); }
  catch (e) {
    results.push({ id, name, status: 'FAIL', error: e.message });
    console.log(`FAIL ${id} ${name} :: ${e.message}`);
    if (fatal) aborted = true;
  }
}

async function call(url, method, path, { headers = {}, body } = {}) {
  const h = { ...headers };
  let payload;
  if (body !== undefined) { h['Content-Type'] = 'application/json'; payload = JSON.stringify(body); }
  const res = await fetch(url + path, { method, headers: h, body: payload });
  const raw = await res.text();
  let json = null;
  try { json = raw ? JSON.parse(raw) : null; } catch { /* no json */ }
  return { status: res.status, json, text: raw, headers: res.headers };
}

function openWs(url, timeoutMs = 5000) {
  return new Promise((resolve, reject) => {
    const ws = new WebSocket(url);
    const t = setTimeout(() => { try { ws.close(); } catch {} reject(new Error('timeout de handshake WS')); }, timeoutMs);
    ws.addEventListener('open', () => { clearTimeout(t); resolve(ws); });
    ws.addEventListener('error', () => { clearTimeout(t); reject(new Error('handshake WS rechazado')); });
  });
}

function waitMessage(ws, predicate, timeoutMs = 10000) {
  return new Promise((resolve, reject) => {
    const t = setTimeout(() => { ws.removeEventListener('message', onMsg); reject(new Error('timeout esperando mensaje del bot')); }, timeoutMs);
    function onMsg(ev) {
      let m;
      try { m = JSON.parse(ev.data); } catch { return; }
      if (predicate(m)) { clearTimeout(t); ws.removeEventListener('message', onMsg); resolve(m); }
    }
    ws.addEventListener('message', onMsg);
  });
}

async function main() {
  const ctx = {};

  await step('C01', 'GET /health -> 200', async () => {
    const r = await call(CHAT, 'GET', '/health');
    check(r.status === 200, `status ${r.status} ${r.text}`);
  }, { fatal: true });

  await step('C02', 'GET /metrics expone métricas Prometheus', async () => {
    const r = await call(CHAT, 'GET', '/metrics');
    check(r.status === 200, `status ${r.status}`);
    check(/^# (HELP|TYPE)/m.test(r.text), `content=${r.text.slice(0, 120)}`);
    check(r.text.includes('chat_'), 'sin métricas chat_*');
  });

  await step('C03', 'CORS chat: origen permitido recibe ACAO', async () => {
    const r = await fetch(`${CHAT}/api/chat/pending`, {
      method: 'OPTIONS',
      headers: { Origin: ALLOWED_ORIGIN, 'Access-Control-Request-Method': 'GET', 'Access-Control-Request-Headers': 'atoken' },
    });
    check([200, 204].includes(r.status), `status ${r.status}`);
    check(r.headers.get('access-control-allow-origin') === ALLOWED_ORIGIN, `ACAO=${r.headers.get('access-control-allow-origin')}`);
  });

  await step('C04', 'CORS chat: origen no listado NO recibe ACAO', async () => {
    const r = await fetch(`${CHAT}/api/chat/pending`, {
      method: 'OPTIONS',
      headers: { Origin: 'http://evil.example', 'Access-Control-Request-Method': 'GET' },
    });
    check(r.headers.get('access-control-allow-origin') === null, `ACAO=${r.headers.get('access-control-allow-origin')}`);
  });

  await step('C05', 'Tokens reales del backend (admin + paciente)', async () => {
    check(!!ADMIN_EMAIL && !!ADMIN_PASSWORD, 'faltan ADMIN_EMAIL/ADMIN_PASSWORD');
    const admin = await call(BASE, 'POST', '/api/admin/login', { body: { email: ADMIN_EMAIL, password: ADMIN_PASSWORD } });
    check(admin.status === 201 && typeof admin.json?.token === 'string', `admin login ${admin.status} ${admin.text}`);
    ctx.atoken = admin.json.token;
    const reg = await call(BASE, 'POST', '/api/auth/register', {
      body: { name: 'Chat E2E', email: `chat.e2e.${RUN}@example.com`, password: 'ChatE2e1234!' },
    });
    check(reg.status === 201 && typeof reg.json?.token === 'string', `register ${reg.status} ${reg.text}`);
    ctx.token = reg.json.token;
  }, { fatal: true });

  await step('C06', 'GET /api/chat/pending sin atoken -> 401', async () => {
    const r = await call(CHAT, 'GET', '/api/chat/pending');
    check(r.status === 401, `status ${r.status} ${r.text}`);
  });

  await step('C07', 'GET /api/chat/pending con token de paciente -> 401', async () => {
    const r = await call(CHAT, 'GET', '/api/chat/pending', { headers: { atoken: ctx.token } });
    check(r.status === 401, `status ${r.status} ${r.text}`);
  });

  await step('C08', 'GET /api/chat/pending con atoken admin -> 200', async () => {
    const r = await call(CHAT, 'GET', '/api/chat/pending', { headers: { atoken: ctx.atoken } });
    check(r.status === 200, `status ${r.status} ${r.text}`);
    check(r.json !== null, 'respuesta no JSON');
  });

  await step('C09', 'WS /ws/chat sin token -> rechazado con 401', async () => {
    let r;
    try {
      r = await call(CHAT, 'GET', '/ws/chat');
    } catch (e) {
      throw new Error(`probe sin token falló en transporte (no es rechazo de auth): ${e.message}`);
    }
    check(r.status === 401, `esperado 401 en el handshake sin token, recibido ${r.status} ${r.text}`);
  });

  await step('C10', 'WS /ws/chat con token (?token=) -> welcome y luego responde el bot', async () => {
    const ws = await openWs(`${WS}/ws/chat?token=${encodeURIComponent(ctx.token)}&lang=es`);
    const welcome = await waitMessage(
      ws,
      (m) => m?.sender === 'bot' && typeof m?.content === 'string' && m.content.length > 0 && !!m.conversationId,
      10000,
    );
    ctx.conversationId = welcome.conversationId;
    const replyPromise = waitMessage(
      ws,
      (m) =>
        m?.sender === 'bot' &&
        typeof m?.content === 'string' &&
        m.content.length > 0 &&
        m.conversationId === ctx.conversationId &&
        m.event === undefined,
      10000,
    );
    ws.send(JSON.stringify({ content: 'hola' }));
    const reply = await replyPromise;
    check(reply.id !== welcome.id, 'la respuesta del bot es el welcome inicial, no una respuesta al mensaje');
    ws.close();
  }, { fatal: true });

  await step('C11', 'GET /api/chat/history/:id con token de paciente -> 200', async () => {
    const r = await call(CHAT, 'GET', `/api/chat/history/${ctx.conversationId}`, { headers: { token: ctx.token } });
    check(r.status === 200, `status ${r.status} ${r.text}`);
    check(r.json !== null, 'history no JSON');
  });

  await step('C12', 'GET /api/chat/history/:id con atoken admin -> 200', async () => {
    const r = await call(CHAT, 'GET', `/api/chat/history/${ctx.conversationId}`, { headers: { atoken: ctx.atoken } });
    check(r.status === 200, `status ${r.status} ${r.text}`);
  });

  await step('C13', 'GET /api/chat/history/:id sin credenciales -> 401', async () => {
    const r = await call(CHAT, 'GET', `/api/chat/history/${ctx.conversationId}`);
    check(r.status === 401, `status ${r.status} ${r.text}`);
  });

  await step('C14', 'PATCH /api/chat/close/:id con atoken admin -> 200', async () => {
    const r = await call(CHAT, 'PATCH', `/api/chat/close/${ctx.conversationId}`, { headers: { atoken: ctx.atoken } });
    check(r.status === 200, `status ${r.status} ${r.text}`);
  });

  await step('C15', 'WS con token inválido -> 401 (no 429 por rate limit)', async () => {
    // /ws/*: 10 req/min, burst 2. C09+C10 agotan el burst: esperamos 1 token (~6 s).
    await new Promise((r) => setTimeout(r, 7000));
    // HandleUserWS valida el token antes del upgrade -> GET plano devuelve 401 JSON.
    const r = await call(CHAT, 'GET', '/ws/chat?token=not-a-jwt');
    check(r.status === 401, `status ${r.status} ${r.text}`);
    check(/unauthorized/i.test(r.text), `body ${r.text}`);
  });

  console.log('\n===== RESUMEN CHAT =====');
  for (const r of results) console.log(`${r.status.padEnd(4)} ${r.id} ${r.name}${r.error ? ' :: ' + r.error : ''}`);
  const failed = results.filter((r) => r.status === 'FAIL').length;
  console.log(`\nTOTAL ${results.length} | FAIL ${failed}`);
  process.exit(failed ? 1 : 0);
}

main().catch((e) => { console.error('ERROR INESPERADO:', e); process.exit(1); });
