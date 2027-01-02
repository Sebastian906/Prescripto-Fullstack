#!/usr/bin/env node
/**
 * scripts/e2e/system.e2e.mjs
 * E2E de sistema contra backend real + MongoDB real. Sin dependencias.
 * Uso: node scripts/e2e/system.e2e.mjs
 * Env opcionales:
 *   E2E_BASE_URL=http://localhost:3000
 *   E2E_ALLOWED_ORIGIN=http://localhost:5173
 *   ADMIN_EMAIL / ADMIN_PASSWORD (si faltan, se cargan de backend/.env)
 */
import { existsSync } from 'node:fs';

const BASE = (process.env.E2E_BASE_URL ?? 'http://localhost:3000').replace(/\/$/, '');
if ((!process.env.ADMIN_EMAIL || !process.env.ADMIN_PASSWORD) && existsSync('backend/.env')) {
  process.loadEnvFile('backend/.env');
}
const ADMIN_EMAIL = process.env.ADMIN_EMAIL;
const ADMIN_PASSWORD = process.env.ADMIN_PASSWORD;
if (!ADMIN_EMAIL || !ADMIN_PASSWORD) {
  console.error('Falta ADMIN_EMAIL/ADMIN_PASSWORD (export o backend/.env)');
  process.exit(2);
}

const RUN = Date.now().toString(36);
const PASSWORD = 'E2ePass1234!';
const ALLOWED_ORIGIN = process.env.E2E_ALLOWED_ORIGIN ?? 'http://localhost:5173';
const DAY1 = { key: '20_7_2030', query: '20/7/2030', time: '10:00 AM' };
const DAY2 = { key: '21_7_2030', query: '21/7/2030', time: '10:00 AM' };
const DAY3 = { key: '22_7_2030', query: '22/7/2030', time: '10:00 AM' };
const PNG_1X1 = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
  'base64',
);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

const results = [];
let aborted = false;

function check(cond, msg) {
  if (!cond) throw new Error(msg);
}
const text = (r) =>
  typeof r.json?.message === 'string' ? r.json.message : JSON.stringify(r.json?.message ?? r.json ?? r.text);

async function step(id, name, fn, { fatal = false } = {}) {
  if (aborted) {
    results.push({ id, name, status: 'SKIP' });
    console.log(`SKIP ${id} ${name}`);
    return;
  }
  try {
    await fn();
    results.push({ id, name, status: 'PASS' });
    console.log(`PASS ${id} ${name}`);
  } catch (e) {
    results.push({ id, name, status: 'FAIL', error: e.message });
    console.log(`FAIL ${id} ${name} :: ${e.message}`);
    if (fatal) aborted = true;
  }
}

async function req(method, path, { token, atoken, dtoken, body, form, headers = {} } = {}) {
  const h = { ...headers };
  if (token) h.token = token;
  if (atoken) h.atoken = atoken;
  if (dtoken) h.dtoken = dtoken;
  let payload;
  if (form) payload = form;
  else if (body !== undefined) {
    h['Content-Type'] = 'application/json';
    payload = JSON.stringify(body);
  }
  const res = await fetch(BASE + path, { method, headers: h, body: payload });
  const raw = await res.text();
  let json = null;
  try {
    json = raw ? JSON.parse(raw) : null;
  } catch {
    /* no-json */
  }
  return { status: res.status, json, text: raw, headers: res.headers };
}

function doctorForm(email, name, speciality) {
  const fd = new FormData();
  fd.append('image', new Blob([PNG_1X1], { type: 'image/png' }), 'tiny.png');
  fd.append('name', name);
  fd.append('email', email);
  fd.append('password', PASSWORD);
  fd.append('speciality', speciality);
  fd.append('degree', 'MBBS');
  fd.append('experience', '5 Years');
  fd.append('about', 'Doctor generado por e2e');
  fd.append('fees', '50');
  fd.append('address', JSON.stringify({ line1: '123 E2E Street', line2: 'Suite 1' }));
  return fd;
}

async function main() {
  const ctx = {};

  await step('S01', 'GET /api/health + X-Request-Id echo', async () => {
    const r = await req('GET', '/api/health', { headers: { 'x-request-id': 'e2e-fixed-123' } });
    check(r.status === 200, `status ${r.status} ${r.text}`);
    check(r.json?.status === 'ok', `body ${r.text}`);
    check(r.headers.get('x-request-id') === 'e2e-fixed-123', `request-id=${r.headers.get('x-request-id')}`);
  }, { fatal: true });

  await step('S02', 'CORS preflight: origen permitido recibe ACAO', async () => {
    const r = await fetch(`${BASE}/api/auth/login`, {
      method: 'OPTIONS',
      headers: {
        Origin: ALLOWED_ORIGIN,
        'Access-Control-Request-Method': 'POST',
        'Access-Control-Request-Headers': 'content-type,token',
      },
    });
    check([200, 204].includes(r.status), `status ${r.status}`);
    check(r.headers.get('access-control-allow-origin') === ALLOWED_ORIGIN, `ACAO=${r.headers.get('access-control-allow-origin')}`);
  });

  await step('S03', 'CORS preflight: origen no listado NO recibe ACAO', async () => {
    const r = await fetch(`${BASE}/api/auth/login`, {
      method: 'OPTIONS',
      headers: { Origin: 'http://evil.example', 'Access-Control-Request-Method': 'POST' },
    });
    check(r.headers.get('access-control-allow-origin') === null, `ACAO=${r.headers.get('access-control-allow-origin')}`);
  });

  await step('S04', 'POST /api/admin/login (admin)', async () => {
    const r = await req('POST', '/api/admin/login', { body: { email: ADMIN_EMAIL, password: ADMIN_PASSWORD } });
    check(r.status === 201, `status ${r.status} ${r.text}`);
    check(r.json?.success === true && typeof r.json?.token === 'string', `body ${r.text}`);
    ctx.adminToken = r.json.token;
  }, { fatal: true });

  await step('S05', 'POST /api/admin/login credenciales inválidas -> 401', async () => {
    const r = await req('POST', '/api/admin/login', { body: { email: ADMIN_EMAIL, password: 'wrong-password' } });
    check(r.status === 401, `status ${r.status} ${r.text}`);
  });

  await step('S06', 'POST /api/specialities crea especialidad', async () => {
    ctx.speciality = `E2E Cardio ${RUN}`;
    const r = await req('POST', '/api/specialities', {
      atoken: ctx.adminToken,
      body: { name: ctx.speciality, slug: `e2e-cardio-${RUN}` },
    });
    check(r.status === 201, `status ${r.status} ${r.text}`);
  });

  await step('S07', 'POST /api/admin/add-doctor (multipart) + resolución de id', async () => {
    ctx.docEmail = `e2e.doctor.${RUN}@example.com`;
    const r = await req('POST', '/api/admin/add-doctor', {
      atoken: ctx.adminToken,
      form: doctorForm(ctx.docEmail, 'Dr E2E Uno', ctx.speciality),
    });
    check(r.status === 201, `status ${r.status} ${r.text}`);
    check(r.json?.success === true, `body ${r.text}`);
    const list = await req('GET', '/api/admin/all-doctors', { atoken: ctx.adminToken });
    check(list.status === 200, `list status ${list.status}`);
    const doc = (list.json?.doctors ?? []).find((d) => d.email === ctx.docEmail);
    check(!!doc?._id, 'doctor no encontrado en /api/admin/all-doctors');
    ctx.docId = doc._id;
  }, { fatal: true });

  await step('S08', 'POST /api/doctors/login devuelve dtoken', async () => {
    const r = await req('POST', '/api/doctors/login', { body: { email: ctx.docEmail, password: PASSWORD } });
    check(r.status === 201, `status ${r.status} ${r.text}`);
    check(typeof r.json?.token === 'string', `body ${r.text}`);
    ctx.dtoken = r.json.token;
  }, { fatal: true });

  await step('S09', 'POST /api/auth/register paciente', async () => {
    ctx.patientEmail = `e2e.patient.${RUN}@example.com`;
    const r = await req('POST', '/api/auth/register', {
      body: { name: 'E2E Paciente', email: ctx.patientEmail, password: PASSWORD },
    });
    check(r.status === 201, `status ${r.status} ${r.text}`);
    check(r.json?.success === true && typeof r.json?.token === 'string', `body ${r.text}`);
    ctx.token = r.json.token;
  }, { fatal: true });

  await step('S10', 'POST /api/auth/login ok + password incorrecta -> 401', async () => {
    const ok = await req('POST', '/api/auth/login', { body: { email: ctx.patientEmail, password: PASSWORD } });
    check(ok.status === 201 && typeof ok.json?.token === 'string', `login ${ok.status} ${ok.text}`);
    const bad = await req('POST', '/api/auth/login', { body: { email: ctx.patientEmail, password: 'wrong-password' } });
    check(bad.status === 401, `bad login ${bad.status} ${bad.text}`);
  });

  await step('S11', 'Authz: sin token / header equivocado / token de paciente en ruta admin', async () => {
    const noToken = await req('GET', '/api/appointments/user-appointments');
    check(noToken.status === 401, `sin token ${noToken.status}`);
    const wrong = await req('GET', '/api/appointments/user-appointments', { dtoken: ctx.dtoken });
    check(wrong.status === 401, `dtoken en ruta de paciente ${wrong.status}`);
    const wrongAdminHeader = await req('GET', '/api/admin/all-doctors', { token: ctx.token });
    check(wrongAdminHeader.status === 401, `header equivocado en ruta admin ${wrongAdminHeader.status}`);
    const patientAsAdmin = await req('GET', '/api/admin/all-doctors', { atoken: ctx.token });
    check(patientAsAdmin.status === 401, `token de paciente en atoken ${patientAsAdmin.status}`);
  });

  await step('S12', 'ValidationPipe global: enum inválido y campo extra -> 400 por separado', async () => {
    const badStatus = await req('POST', '/api/consents', {
      token: ctx.token,
      body: { scope: 'treatment', version: '1.0', status: 'weird' },
    });
    check(badStatus.status === 400, `enum inválido status ${badStatus.status} ${badStatus.text}`);
    check(text(badStatus).toLowerCase().includes('status'), `message=${text(badStatus)}`);

    const extraField = await req('POST', '/api/consents', {
      token: ctx.token,
      body: { scope: 'treatment', version: '1.0', status: 'granted', hack: true },
    });
    check(extraField.status === 400, `campo extra status ${extraField.status} ${extraField.text}`);
    const extraMsg = text(extraField).toLowerCase();
    check(extraMsg.includes('hack') && extraMsg.includes('should not exist'), `message=${text(extraField)}`);
  });

  await step('S13', 'POST /api/consents (granted) + GET /api/consents/mine', async () => {
    const up = await req('POST', '/api/consents', {
      token: ctx.token,
      body: { scope: 'treatment', version: '1.0', status: 'granted' },
    });
    check(up.status === 201, `upsert ${up.status} ${up.text}`);
    const mine = await req('GET', '/api/consents/mine', { token: ctx.token });
    check(mine.status === 200, `mine ${mine.status} ${mine.text}`);
    const list = Array.isArray(mine.json) ? mine.json : (mine.json?.consents ?? []);
    check(list.some((c) => c.scope === 'treatment' && c.status === 'granted'), `consents=${JSON.stringify(list)}`);
  });

  await step('S14', 'GET available-slots incluye 10:00 AM en el día 1', async () => {
    const r = await req('GET', `/api/appointments/available-slots?docId=${ctx.docId}&date=${DAY1.query}`);
    check(r.status === 200 && r.json?.success === true, `status ${r.status} ${r.text}`);
    check(Array.isArray(r.json.slots) && r.json.slots.includes(DAY1.time), `slots=${JSON.stringify(r.json.slots)}`);
  });

  await step('S15', 'POST book-appointment (día 1, 10:00 AM)', async () => {
    const r = await req('POST', '/api/appointments/book-appointment', {
      token: ctx.token,
      body: { docId: ctx.docId, slotDate: DAY1.key, slotTime: DAY1.time },
    });
    check(r.status === 201, `status ${r.status} ${r.text}`);
    check(r.json?.success === true, `body ${r.text}`);
    check(r.json?.message === 'Appointment booked successfully', `message=${r.json?.message}`);
  }, { fatal: true });

  await step('S16', 'Mismo slot de nuevo -> 400 (slot ocupado)', async () => {
    const r = await req('POST', '/api/appointments/book-appointment', {
      token: ctx.token,
      body: { docId: ctx.docId, slotDate: DAY1.key, slotTime: DAY1.time },
    });
    check(r.status === 400, `status ${r.status} ${r.text}`);
    check(/Slot not available|Slot was just taken/i.test(text(r)), `message=${text(r)}`);
  });

  await step('S17', 'GET user-appointments devuelve la cita recién creada', async () => {
    const r = await req('GET', '/api/appointments/user-appointments', { token: ctx.token });
    check(r.status === 200 && r.json?.success === true, `status ${r.status} ${r.text}`);
    const appt = (r.json.appointments ?? []).find(
      (a) => a.slotDate === DAY1.key && a.slotTime === DAY1.time && String(a.docId) === String(ctx.docId),
    );
    check(!!appt, `cita no encontrada: ${JSON.stringify(r.json.appointments ?? []).slice(0, 300)}`);
    ctx.appointmentId = appt._id;
    check(appt.payment === false && appt.isCompleted === false && appt.cancelled === false, `flags=${JSON.stringify(appt)}`);
  }, { fatal: true });

  await step('S18', 'available-slots ya no ofrece 10:00 AM en el día 1', async () => {
    const r = await req('GET', `/api/appointments/available-slots?docId=${ctx.docId}&date=${DAY1.query}`);
    check(r.status === 200, `status ${r.status}`);
    check(r.json?.success === true, `body ${r.text}`);
    check(Array.isArray(r.json?.slots), `slots no es array: ${r.text}`);
    check(!r.json.slots.includes(DAY1.time), `slots=${JSON.stringify(r.json.slots)}`);
  });

  await step('S19', 'PATCH payment-cod marca la cita pagada (COD)', async () => {
    const r = await req('PATCH', '/api/appointments/payment-cod', {
      token: ctx.token,
      body: { appointmentId: ctx.appointmentId },
    });
    check(r.status === 200, `status ${r.status} ${r.text}`);
    check(r.json?.success === true && r.json?.message === 'Payment confirmed (Cash on Delivery)', `body ${r.text}`);
  });

  await step('S20', 'PATCH payment-cod repetido -> 400 already paid', async () => {
    const r = await req('PATCH', '/api/appointments/payment-cod', {
      token: ctx.token,
      body: { appointmentId: ctx.appointmentId },
    });
    check(r.status === 400, `status ${r.status} ${r.text}`);
    check(/already paid/i.test(text(r)), `message=${text(r)}`);
  });

  await step('S21', 'GET verify-payment -> Payment verified successfully', async () => {
    const r = await req('GET', `/api/appointments/verify-payment/${ctx.appointmentId}`, { token: ctx.token });
    check(r.status === 200, `status ${r.status} ${r.text}`);
    check(r.json?.success === true && r.json?.message === 'Payment verified successfully', `body ${r.text}`);
  });

  await step('S22', 'GET /api/payments/:appointmentId (admin) -> status paid/cod', async () => {
    const r = await req('GET', `/api/payments/${ctx.appointmentId}`, { atoken: ctx.adminToken });
    check(r.status === 200 && r.json?.success === true, `status ${r.status} ${r.text}`);
    check(r.json?.payment?.status === 'paid', `payment=${JSON.stringify(r.json?.payment)}`);
    check(r.json?.payment?.method === 'cod', `method=${r.json?.payment?.method}`);
    check(Number(r.json?.payment?.amount) > 0, `amount=${r.json?.payment?.amount}`);
  });

  await step('S23', 'GET /api/notifications: fan-out booked + paid (poll)', async () => {
    let list = [];
    let last;
    for (let i = 0; i < 4; i++) {
      last = await req('GET', '/api/notifications', { token: ctx.token });
      check(last.status === 200, `status ${last.status} ${last.text}`);
      check(Array.isArray(last.json?.notifications), `notifications no es array: ${last.text}`);
      list = last.json.notifications;
      if (list.some((n) => n.type === 'booked') && list.some((n) => n.type === 'paid')) break;
      await sleep(300);
    }
    check(list.some((n) => n.type === 'booked'), `sin notificación booked: ${JSON.stringify(list.map((n) => n.type))}`);
    check(list.some((n) => n.type === 'paid'), `sin notificación paid: ${JSON.stringify(list.map((n) => n.type))}`);
    ctx.notification = list.find((n) => n.type === 'booked');
    ctx.paidNotification = list.find((n) => n.type === 'paid');
    check(typeof last?.json?.unreadCount === 'number', `unreadCount ausente en el último poll: ${last?.text}`);
  });

  await step('S24', 'PATCH /api/notifications/:id/read sella readAt y sale de unreadOnly', async () => {
    const r = await req('PATCH', `/api/notifications/${ctx.notification._id}/read`, { token: ctx.token });
    check(r.status === 200, `status ${r.status} ${r.text}`);
    check(!!(r.json?.readAt ?? r.json?.notification?.readAt), `sin readAt: ${r.text}`);
    const unread = await req('GET', '/api/notifications?unreadOnly=true', { token: ctx.token });
    check(unread.status === 200, `unread ${unread.status}`);
    const unreadList = unread.json?.notifications;
    check(Array.isArray(unreadList), `notifications no es array: ${unread.text}`);
    check(!unreadList.some((n) => n._id === ctx.notification._id), 'la notificación leída sigue en unreadOnly');
    check(unreadList.some((n) => n._id === ctx.paidNotification?._id), 'la notificación paid no aparece en unreadOnly');
  });

  await step('S25', 'PATCH /api/doctors/complete-appointment (dtoken)', async () => {
    const r = await req('PATCH', '/api/doctors/complete-appointment', {
      dtoken: ctx.dtoken,
      body: { appointmentId: ctx.appointmentId },
    });
    check(r.status === 200, `status ${r.status} ${r.text}`);
    check(r.json?.success === true && r.json?.message === 'Appointment Completed', `body ${r.text}`);
  });

  await step('S26', 'Completar de nuevo -> 400 already completed', async () => {
    const r = await req('PATCH', '/api/doctors/complete-appointment', {
      dtoken: ctx.dtoken,
      body: { appointmentId: ctx.appointmentId },
    });
    check(r.status === 400, `status ${r.status} ${r.text}`);
    check(/already completed/i.test(text(r)), `message=${text(r)}`);
  });

  await step('S27', 'Notificación completed visible para el paciente (poll)', async () => {
    let found = false;
    for (let i = 0; i < 4 && !found; i++) {
      const r = await req('GET', '/api/notifications', { token: ctx.token });
      found = (r.json?.notifications ?? []).some((n) => n.type === 'completed');
      if (!found) await sleep(300);
    }
    check(found, 'sin notificación completed');
  });

  await step('S28', 'POST /api/medical-records (dtoken) crea el registro', async () => {
    ctx.notes = `Fiebre y tos de 3 días (e2e ${RUN}).`;
    const r = await req('POST', '/api/medical-records', {
      dtoken: ctx.dtoken,
      body: { appointmentId: ctx.appointmentId, diagnosis: 'upper-respiratory-infection', notes: ctx.notes },
    });
    check(r.status === 201, `status ${r.status} ${r.text}`);
    check(r.json?.success === true && typeof r.json?.id === 'string', `body ${r.text}`);
    ctx.recordId = r.json.id;
  }, { fatal: true });

  await step('S29', 'Segundo registro para la misma cita -> 409', async () => {
    const r = await req('POST', '/api/medical-records', {
      dtoken: ctx.dtoken,
      body: { appointmentId: ctx.appointmentId, diagnosis: 'follow-up', notes: 'duplicado' },
    });
    check(r.status === 409, `status ${r.status} ${r.text}`);
    check(/already exists/i.test(text(r)), `message=${text(r)}`);
  });

  await step('S30', 'Paciente lee sus registros (notas desencriptadas)', async () => {
    const r = await req('GET', '/api/medical-records/mine', { token: ctx.token });
    check(r.status === 200 && r.json?.success === true, `status ${r.status} ${r.text}`);
    const rec = (r.json.records ?? []).find((x) => String(x._id) === String(ctx.recordId));
    check(!!rec, 'registro no listado');
    check(rec.notes === ctx.notes, `notes=${rec.notes}`);
  });

  await step('S31', 'Doctor lista sus registros', async () => {
    const r = await req('GET', '/api/medical-records/doctor/mine', { dtoken: ctx.dtoken });
    check(r.status === 200 && r.json?.success === true, `status ${r.status} ${r.text}`);
    check((r.json.records ?? []).some((x) => String(x._id) === String(ctx.recordId)), 'registro no listado para el doctor');
  });

  await step('S32', 'Consent gate: revocar consentimiento treatment', async () => {
    const r = await req('POST', '/api/consents', {
      token: ctx.token,
      body: { scope: 'treatment', version: '1.0', status: 'revoked' },
    });
    check(r.status === 201, `status ${r.status} ${r.text}`);
  });

  await step('S33', 'Reservar cita 2 (día 2)', async () => {
    const r = await req('POST', '/api/appointments/book-appointment', {
      token: ctx.token,
      body: { docId: ctx.docId, slotDate: DAY2.key, slotTime: DAY2.time },
    });
    check(r.status === 201 && r.json?.success === true, `status ${r.status} ${r.text}`);
    const list = await req('GET', '/api/appointments/user-appointments', { token: ctx.token });
    const appt = (list.json?.appointments ?? []).find((a) => a.slotDate === DAY2.key && a.slotTime === DAY2.time);
    check(!!appt?._id, 'cita 2 no encontrada');
    ctx.appt2Id = appt._id;
  });

  await step('S34', 'Doctor completa cita 2', async () => {
    const r = await req('PATCH', '/api/doctors/complete-appointment', {
      dtoken: ctx.dtoken,
      body: { appointmentId: ctx.appt2Id },
    });
    check(r.status === 200 && r.json?.success === true, `status ${r.status} ${r.text}`);
  });

  await step('S35', 'Registro clínico sin consentimiento -> 403', async () => {
    const r = await req('POST', '/api/medical-records', {
      dtoken: ctx.dtoken,
      body: { appointmentId: ctx.appt2Id, diagnosis: 'follow-up', notes: 'sin consentimiento' },
    });
    check(r.status === 403, `status ${r.status} ${r.text}`);
    check(/Active treatment consent required/i.test(text(r)), `message=${text(r)}`);
  });

  await step('S35b', 'Re-otorgar consentimiento treatment', async () => {
    const r = await req('POST', '/api/consents', {
      token: ctx.token,
      body: { scope: 'treatment', version: '1.0', status: 'granted' },
    });
    check(r.status === 201, `status ${r.status} ${r.text}`);
    check(r.json?.status === 'granted', `body ${r.text}`);
  });

  await step('S36', 'Review con PHI en comentario -> 400', async () => {
    const r = await req('POST', '/api/reviews', {
      token: ctx.token,
      body: { appointmentId: ctx.appt2Id, score: 5, comment: 'La paciente tiene diabetes' },
    });
    check(r.status === 400, `status ${r.status} ${r.text}`);
  });

  await step('S37', 'POST /api/prescriptions (dtoken) crea receta', async () => {
    const r = await req('POST', '/api/prescriptions', {
      dtoken: ctx.dtoken,
      body: {
        recordId: ctx.recordId,
        items: [{ drug: 'amoxicillin', dose: '500 mg', frequency: 'cada 8 horas', days: 7 }],
      },
    });
    check(r.status === 201 && r.json?.success === true, `status ${r.status} ${r.text}`);
    ctx.prescriptionId = r.json.id;
    check(typeof ctx.prescriptionId === 'string', `body ${r.text}`);
  });

  await step('S38', 'Paciente lista sus recetas con items', async () => {
    const r = await req('GET', '/api/prescriptions/mine', { token: ctx.token });
    check(r.status === 200 && r.json?.success === true, `status ${r.status} ${r.text}`);
    const rx = (r.json.prescriptions ?? []).find((p) => String(p._id) === String(ctx.prescriptionId));
    check(!!rx, 'receta no listada');
    check(Array.isArray(rx.items) && rx.items[0]?.drug === 'amoxicillin', `items=${JSON.stringify(rx.items)}`);
  });

  await step('S39', 'Doctor lista recetas emitidas', async () => {
    const r = await req('GET', '/api/prescriptions/doctor/mine', { dtoken: ctx.dtoken });
    check(r.status === 200 && r.json?.success === true, `status ${r.status} ${r.text}`);
    check((r.json.prescriptions ?? []).some((p) => String(p._id) === String(ctx.prescriptionId)), 'receta no listada para el doctor');
  });

  await step('S40', 'Revocar receta (1ª vez alreadyRevoked=false, 2ª true)', async () => {
    const a = await req('PATCH', `/api/prescriptions/${ctx.prescriptionId}/revoke`, { dtoken: ctx.dtoken });
    check(a.status === 200 && a.json?.success === true, `1a ${a.status} ${a.text}`);
    check(a.json?.alreadyRevoked === false && !!a.json?.revokedAt, `1a body ${a.text}`);
    const b = await req('PATCH', `/api/prescriptions/${ctx.prescriptionId}/revoke`, { dtoken: ctx.dtoken });
    check(b.status === 200 && b.json?.alreadyRevoked === true, `2a ${b.status} ${b.text}`);
  });

  await step('S41', 'Receta con recordId inválido -> 400 (validación DTO)', async () => {
    const r = await req('POST', '/api/prescriptions', {
      dtoken: ctx.dtoken,
      body: { recordId: 'not-an-id', items: [{ drug: 'amoxicillin', dose: '500 mg', frequency: 'cada 8 horas', days: 7 }] },
    });
    check(r.status === 400, `status ${r.status} ${r.text}`);
    check(/recordId must be a mongodb id/i.test(text(r)), `message=${text(r)}`);
  });

  await step('S42', 'POST /api/reviews crea review (5 estrellas)', async () => {
    const r = await req('POST', '/api/reviews', {
      token: ctx.token,
      body: { appointmentId: ctx.appointmentId, score: 5, comment: 'Excelente atención, puntual y claro.' },
    });
    check(r.status === 201 && r.json?.success === true, `status ${r.status} ${r.text}`);
    check(r.json?.review?.score === 5, `body ${r.text}`);
  });

  await step('S43', 'Review duplicada -> 409', async () => {
    const r = await req('POST', '/api/reviews', {
      token: ctx.token,
      body: { appointmentId: ctx.appointmentId, score: 4, comment: 'Otra review' },
    });
    check(r.status === 409, `status ${r.status} ${r.text}`);
    check(/already exists/i.test(text(r)), `message=${text(r)}`);
  });

  await step('S44', 'GET /api/doctors/:docId/rating agrega la review', async () => {
    const r = await req('GET', `/api/doctors/${ctx.docId}/rating`);
    check(r.status === 200, `status ${r.status} ${r.text}`);
    check(r.json?.reviewCount >= 1, `reviewCount=${r.json?.reviewCount}`);
    check(r.json?.avgScore === 5, `avgScore=${r.json?.avgScore}`);
  });

  await step('S45', 'Waitlist: paciente entra a la lista del día 3', async () => {
    const wantedDate = new Date(2030, 6, 22, 12, 0, 0).toISOString();
    const r = await req('POST', '/api/waitlist', { token: ctx.token, body: { doctorId: ctx.docId, wantedDate } });
    check(r.status === 201 && r.json?.success === true, `status ${r.status} ${r.text}`);
    check(r.json?.entry?.status === 'waiting', `entry=${JSON.stringify(r.json?.entry)}`);
  });

  await step('S46', 'Reservar cita 3 (día 3)', async () => {
    const r = await req('POST', '/api/appointments/book-appointment', {
      token: ctx.token,
      body: { docId: ctx.docId, slotDate: DAY3.key, slotTime: DAY3.time },
    });
    check(r.status === 201 && r.json?.success === true, `status ${r.status} ${r.text}`);
    const list = await req('GET', '/api/appointments/user-appointments', { token: ctx.token });
    const appt = (list.json?.appointments ?? []).find((a) => a.slotDate === DAY3.key && a.slotTime === DAY3.time);
    check(!!appt?._id, 'cita 3 no encontrada');
    ctx.appt3Id = appt._id;
  });

  await step('S47', 'Cancelar cita 3 libera slot y promueve waitlist', async () => {
    const r = await req('PATCH', '/api/appointments/cancel-appointment', {
      token: ctx.token,
      body: { appointmentId: ctx.appt3Id },
    });
    check(r.status === 200 && r.json?.success === true, `status ${r.status} ${r.text}`);
    check(r.json?.message === 'Appointment cancelled successfully', `message=${r.json?.message}`);
  });

  await step('S48', 'GET /api/waitlist/mine muestra la entrada promoted', async () => {
    const r = await req('GET', '/api/waitlist/mine', { token: ctx.token });
    check(r.status === 200 && r.json?.success === true, `status ${r.status} ${r.text}`);
    const entry = (r.json.entries ?? []).find((e) => e.status === 'promoted');
    check(!!entry, `entries=${JSON.stringify(r.json.entries ?? [])}`);
  });

  await step('S49', 'Cancelar cita 3 de nuevo -> 400 Already cancelled', async () => {
    const r = await req('PATCH', '/api/appointments/cancel-appointment', {
      token: ctx.token,
      body: { appointmentId: ctx.appt3Id },
    });
    check(r.status === 400, `status ${r.status} ${r.text}`);
    check(/Already cancelled/i.test(text(r)), `message=${text(r)}`);
  });

  await step('S50', 'Audit: cancelación de la cita 3 registrada', async () => {
    const r = await req('GET', `/api/audit/by-entity/${ctx.appt3Id}`, { atoken: ctx.adminToken });
    check(r.status === 200, `status ${r.status} ${r.text}`);
    const list = Array.isArray(r.json) ? r.json : (r.json?.entries ?? r.json?.logs ?? []);
    check(list.some((e) => e.action === 'appointment.cancel'), `audit=${JSON.stringify(list).slice(0, 300)}`);
  });

  await step('S51', 'Segundo doctor para referrals', async () => {
    ctx.doc2Email = `e2e.doctor2.${RUN}@example.com`;
    const add = await req('POST', '/api/admin/add-doctor', {
      atoken: ctx.adminToken,
      form: doctorForm(ctx.doc2Email, 'Dr E2E Dos', ctx.speciality),
    });
    check(add.status === 201, `add ${add.status} ${add.text}`);
    const login = await req('POST', '/api/doctors/login', { body: { email: ctx.doc2Email, password: PASSWORD } });
    check(login.status === 201 && typeof login.json?.token === 'string', `login ${login.status} ${login.text}`);
    ctx.dtoken2 = login.json.token;
    const list = await req('GET', '/api/admin/all-doctors', { atoken: ctx.adminToken });
    const doc2 = (list.json?.doctors ?? []).find((d) => d.email === ctx.doc2Email);
    check(!!doc2?._id, 'doctor2 no resuelto');
    ctx.doc2Id = doc2._id;
  });

  await step('S52', 'POST /api/referrals (doctor 1 -> doctor 2) + auto-referencia 400', async () => {
    const ok = await req('POST', '/api/referrals', {
      dtoken: ctx.dtoken,
      body: { toDoctorId: ctx.doc2Id, reason: 'cardiology-evaluation' },
    });
    check(ok.status === 201 && ok.json?.success === true, `status ${ok.status} ${ok.text}`);
    const self = await req('POST', '/api/referrals', {
      dtoken: ctx.dtoken,
      body: { toDoctorId: ctx.docId, reason: 'general-consultation' },
    });
    check(self.status === 400, `self ${self.status} ${self.text}`);
    check(/Self-referral/i.test(text(self)), `message=${text(self)}`);
  });

  await step('S53', 'GET /api/referrals/to/:doctor2 (admin) incluye al referente', async () => {
    const r = await req('GET', `/api/referrals/to/${ctx.doc2Id}`, { atoken: ctx.adminToken });
    check(r.status === 200 && r.json?.success === true, `status ${r.status} ${r.text}`);
    check(r.json?.totalReferrers >= 1, `totalReferrers=${r.json?.totalReferrers}`);
  });

  await step('S54', 'Aislamiento: doctor 2 no lee registro clínico ni receta del doctor 1', async () => {
    const rec = await req('GET', `/api/medical-records/doctor/${ctx.recordId}`, { dtoken: ctx.dtoken2 });
    check(rec.status === 403, `record ${rec.status} ${rec.text}`);
    const rx = await req('GET', `/api/prescriptions/doctor/${ctx.prescriptionId}`, { dtoken: ctx.dtoken2 });
    check(rx.status === 403, `prescription ${rx.status} ${rx.text}`);
  });

  await step('S55', 'Refund admin del pago COD -> status refunded', async () => {
    const r = await req('POST', `/api/payments/${ctx.appointmentId}/refund`, {
      atoken: ctx.adminToken,
      body: {},
    });
    check(r.status === 201 && r.json?.success === true, `status ${r.status} ${r.text}`);
    check(r.json?.payment?.status === 'refunded', `payment=${JSON.stringify(r.json?.payment)}`);
    check(Number(r.json?.payment?.refundedAmount) > 0, `refundedAmount=${r.json?.payment?.refundedAmount}`);
  });

  await step('S56', 'verify-payment tras refund -> success=false Payment was refunded', async () => {
    const r = await req('GET', `/api/appointments/verify-payment/${ctx.appointmentId}`, { token: ctx.token });
    check(r.status === 200, `status ${r.status} ${r.text}`);
    check(r.json?.success === false && r.json?.message === 'Payment was refunded', `body ${r.text}`);
  });

  await step('S57', 'Admin: appointments y dashboard responden', async () => {
    const appts = await req('GET', '/api/admin/appointments', { atoken: ctx.adminToken });
    check(appts.status === 200 && appts.json?.success === true, `appointments ${appts.status} ${appts.text}`);
    check((appts.json.appointments ?? []).some((a) => String(a._id) === String(ctx.appointmentId)), 'cita 1 ausente en admin');
    const dash = await req('GET', '/api/admin/dashboard', { atoken: ctx.adminToken });
    check(dash.status === 200 && dash.json?.success === true, `dashboard ${dash.status} ${dash.text}`);
  });

  console.log('\n===== RESUMEN =====');
  for (const r of results) console.log(`${r.status.padEnd(4)} ${r.id} ${r.name}${r.error ? ' :: ' + r.error : ''}`);
  const failed = results.filter((r) => r.status === 'FAIL').length;
  console.log(`\nTOTAL ${results.length} | PASS ${results.length - failed - results.filter((r) => r.status === 'SKIP').length} | FAIL ${failed} | SKIP ${results.filter((r) => r.status === 'SKIP').length}`);
  process.exit(failed ? 1 : 0);
}

main().catch((e) => {
  console.error('ERROR INESPERADO:', e);
  process.exit(1);
});
