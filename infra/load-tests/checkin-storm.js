import { check, sleep } from 'k6';
import http from 'k6/http';
import { Counter } from 'k6/metrics';
import { authHeaders, bootstrapLoadTestEvent } from './lib/setup.js';

const PREPURCHASE_COUNT = 100;
const scanExpectedStatuses = http.expectedStatuses(200, 409);

const checkin200Ok = new Counter('checkin_200_ok');
const checkin409Duplicate = new Counter('checkin_409_duplicate');
const checkinUnexpectedError = new Counter('checkin_unexpected_error');

export const options = {
  setupTimeout: '120s',
  stages: [
    { duration: '10s', target: 30 },
    { duration: '25s', target: 30 },
    { duration: '10s', target: 0 },
  ],
  thresholds: {
    checkin_unexpected_error: ['count==0'],
    checkin_200_ok: ['count>0'],
    checkin_409_duplicate: ['count>0'],
  },
};

export function setup() {
  const ctx = bootstrapLoadTestEvent('checkin-storm');
  const qrTokens = [];

  for (let i = 0; i < PREPURCHASE_COUNT; i += 1) {
    const res = http.post(
      `${ctx.baseUrl}/api/v1/tickets/purchase`,
      JSON.stringify({
        event_id: ctx.eventId,
        ticket_type_id: ctx.ticketTypeId,
        attendee_name: `Storm Attendee ${i + 1}`,
        attendee_email: `storm-${i + 1}@xhibia.local`,
        idempotency_key: `k6-storm-${ctx.eventId.slice(0, 8)}-${i}-${Date.now()}`,
      }),
      {
        headers: authHeaders(ctx.token),
        tags: { name: 'setup_prepurchase_ticket' },
      },
    );

    if (res.status !== 201) {
      throw new Error(`setup prepurchase #${i + 1} failed: status=${res.status} body=${res.body}`);
    }

    const body = res.json();
    const qrToken = body && body.data && body.data.qr_token;
    if (!qrToken) {
      throw new Error(`setup prepurchase #${i + 1} missing qr_token: ${res.body}`);
    }

    qrTokens.push(qrToken);
  }

  return {
    ...ctx,
    qrTokens,
  };
}

export default function (data) {
  // Intentionally mix first-time scans (200 OK) and concurrent/repeat duplicate scans (409 Conflict).
  const idx = Math.floor(Math.random() * data.qrTokens.length);
  const qrToken = data.qrTokens[idx];

  const res = http.post(
    `${data.baseUrl}/api/v1/checkin/scan`,
    JSON.stringify({
      qr_token: qrToken,
      event_id: data.eventId,
    }),
    {
      headers: authHeaders(data.token),
      responseCallback: scanExpectedStatuses,
      tags: { name: 'POST /api/v1/checkin/scan' },
    },
  );

  if (res.status === 200) {
    checkin200Ok.add(1);
  } else if (res.status === 409) {
    checkin409Duplicate.add(1);
  } else {
    checkinUnexpectedError.add(1);
  }

  check(res, {
    'checkin returns 200 OK or 409 Conflict': (r) => r.status === 200 || r.status === 409,
  });

  sleep(0.05);
}
