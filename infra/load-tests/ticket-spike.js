import { check, sleep } from 'k6';
import http from 'k6/http';
import { authHeaders, bootstrapLoadTestEvent } from './lib/setup.js';

export const options = {
  stages: [
    { duration: '15s', target: 10 },
    { duration: '30s', target: 50 },
    { duration: '15s', target: 50 },
  ],
  thresholds: {
    http_req_failed: ['rate<0.01'],
    http_req_duration: ['p(95)<500'],
  },
};

export function setup() {
  return bootstrapLoadTestEvent('ticket-spike');
}

export default function (data) {
  const idempotencyKey = `k6-spike-${data.eventId.slice(0, 8)}-vu${__VU}-iter${__ITER}-${Date.now()}`;

  const res = http.post(
    `${data.baseUrl}/api/v1/tickets/purchase`,
    JSON.stringify({
      event_id: data.eventId,
      ticket_type_id: data.ticketTypeId,
      attendee_name: `Spike Attendee ${__VU}-${__ITER}`,
      attendee_email: `spike-${__VU}-${__ITER}@xhibia.local`,
      idempotency_key: idempotencyKey,
    }),
    {
      headers: authHeaders(data.token),
      tags: { name: 'POST /api/v1/tickets/purchase' },
    },
  );

  check(res, {
    'purchase returns 201 Created': (r) => r.status === 201,
    'ticket issued with qr_token': (r) => {
      if (r.status !== 201) {
        return false;
      }
      const body = r.json();
      return Boolean(body && body.data && body.data.status === 'issued' && body.data.qr_token);
    },
  });

  sleep(0.05);
}
