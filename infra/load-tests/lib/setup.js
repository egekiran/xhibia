import http from 'k6/http';

const DEFAULT_BASE_URL = 'http://host.docker.internal:8080';

export function getBaseUrl() {
  return (__ENV.BASE_URL || DEFAULT_BASE_URL).replace(/\/+$/, '');
}

export function authHeaders(token) {
  return {
    Accept: 'application/json',
    'Content-Type': 'application/json',
    Authorization: `Bearer ${token}`,
  };
}

function requireEnv(name) {
  const value = (__ENV[name] || '').trim();
  if (!value) {
    throw new Error(`Missing required k6 environment variable: ${name}`);
  }
  return value;
}

function parseJson(res, context) {
  try {
    return res.json();
  } catch (err) {
    throw new Error(`${context}: invalid JSON response (status=${res.status}): ${res.body}`);
  }
}

export function bootstrapLoadTestEvent(scenarioTag) {
  const baseUrl = getBaseUrl();
  const email = requireEnv('SUPER_ADMIN_EMAIL');
  const password = requireEnv('SUPER_ADMIN_PASSWORD');

  // 1. Authenticate as super_admin.
  const loginRes = http.post(
    `${baseUrl}/api/v1/auth/login`,
    JSON.stringify({ email, password }),
    {
      headers: {
        Accept: 'application/json',
        'Content-Type': 'application/json',
      },
      tags: { name: 'setup_login' },
    },
  );

  if (loginRes.status !== 200) {
    throw new Error(`setup login failed: status=${loginRes.status} body=${loginRes.body}`);
  }

  const loginBody = parseJson(loginRes, 'setup login');
  const token = loginBody.data && loginBody.data.access_token;
  const userId = loginBody.data && loginBody.data.user && loginBody.data.user.id;
  if (!token || !userId) {
    throw new Error(`setup login missing token or user.id: ${loginRes.body}`);
  }

  // 2. Create and publish a dedicated load-test event.
  const suffix = `${Date.now()}-${Math.floor(Math.random() * 100000)}`;
  const startsAt = new Date(Date.now() + 24 * 60 * 60 * 1000).toISOString();
  const endsAt = new Date(Date.now() + 72 * 60 * 60 * 1000).toISOString();

  const eventRes = http.post(
    `${baseUrl}/api/v1/events`,
    JSON.stringify({
      organizer_id: userId,
      title: `k6 ${scenarioTag} Event ${suffix}`,
      slug: `k6-${scenarioTag}-${suffix}`,
      description: 'Automated k6 load-test event.',
      venue: 'Xhibia Benchmark Hall',
      starts_at: startsAt,
      ends_at: endsAt,
      status: 'published',
    }),
    {
      headers: authHeaders(token),
      tags: { name: 'setup_create_event' },
    },
  );

  if (eventRes.status !== 201) {
    throw new Error(`setup create event failed: status=${eventRes.status} body=${eventRes.body}`);
  }

  const eventBody = parseJson(eventRes, 'setup create event');
  const eventId = eventBody.data && eventBody.data.id;
  if (!eventId) {
    throw new Error(`setup create event missing data.id: ${eventRes.body}`);
  }

  if (eventBody.data.status !== 'published') {
    const publishRes = http.patch(
      `${baseUrl}/api/v1/events/${eventId}`,
      JSON.stringify({ status: 'published' }),
      {
        headers: authHeaders(token),
        tags: { name: 'setup_publish_event' },
      },
    );
    if (publishRes.status !== 200) {
      throw new Error(`setup publish event failed: status=${publishRes.status} body=${publishRes.body}`);
    }
  }

  // 3. Create a high-quota (50,000) free ticket type.
  const ticketTypeRes = http.post(
    `${baseUrl}/api/v1/tickets/types`,
    JSON.stringify({
      event_id: eventId,
      name: `k6 Free Pass (${scenarioTag})`,
      price_minor: 0,
      currency: 'USD',
      quota: 50000,
      is_active: true,
    }),
    {
      headers: authHeaders(token),
      tags: { name: 'setup_create_ticket_type' },
    },
  );

  if (ticketTypeRes.status !== 201) {
    throw new Error(
      `setup create ticket type failed: status=${ticketTypeRes.status} body=${ticketTypeRes.body}`,
    );
  }

  const ticketTypeBody = parseJson(ticketTypeRes, 'setup create ticket type');
  const ticketTypeId = ticketTypeBody.data && ticketTypeBody.data.id;
  if (!ticketTypeId) {
    throw new Error(`setup create ticket type missing data.id: ${ticketTypeRes.body}`);
  }

  return {
    baseUrl,
    token,
    eventId,
    ticketTypeId,
  };
}
