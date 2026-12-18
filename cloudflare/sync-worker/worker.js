function json(data, status = 200) {
  return new Response(JSON.stringify(data), {
    status,
    headers: { 'content-type': 'application/json; charset=utf-8' },
  });
}

async function sha256Hex(text) {
  const bytes = new TextEncoder().encode(text);
  const digest = await crypto.subtle.digest('SHA-256', bytes);
  return [...new Uint8Array(digest)].map((b) => b.toString(16).padStart(2, '0')).join('');
}

function safeEqual(a, b) {
  if (typeof a !== 'string' || typeof b !== 'string' || a.length !== b.length) return false;
  let out = 0;
  for (let i = 0; i < a.length; i++) out |= a.charCodeAt(i) ^ b.charCodeAt(i);
  return out === 0;
}

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    if (request.method === 'GET' && url.pathname === '/v1/health') return json({ ok: true });
    if (url.pathname !== '/v1/batches') return json({ error: 'not found' }, 404);

    const header = request.headers.get('Authorization') || '';
    const token = header.startsWith('Bearer ') ? header.slice(7).trim() : '';
    const expected = (env.AUTH_TOKEN_SHA256 || '').toLowerCase();
    if (!token || !expected || !safeEqual(await sha256Hex(token), expected)) {
      return json({ error: 'unauthorized' }, 401);
    }

    if (request.method === 'GET') {
      const after = Number.parseInt(url.searchParams.get('after') || '0', 10) || 0;
      let limit = Number.parseInt(url.searchParams.get('limit') || '200', 10) || 200;
      if (limit < 1) limit = 1;
      if (limit > 500) limit = 500;
      const { results } = await env.DB.prepare(
        'SELECT id, device_id AS deviceId, seq, nonce, ciphertext, created_at AS createdAt FROM sync_batches WHERE id > ? ORDER BY id ASC LIMIT ?'
      ).bind(after, limit).all();
      const batches = results || [];
      const cursor = batches.length ? batches[batches.length - 1].id : after;
      return json({ batches, cursor });
    }

    if (request.method === 'POST') {
      let body;
      try {
        body = await request.json();
      } catch {
        return json({ error: 'invalid json' }, 400);
      }
      const { deviceId, seq, nonce, ciphertext } = body || {};
      if (typeof deviceId !== 'string' || deviceId.length < 1 || deviceId.length > 64) {
        return json({ error: 'invalid deviceId' }, 400);
      }
      if (!Number.isInteger(seq) || seq <= 0 || seq > Number.MAX_SAFE_INTEGER) {
        return json({ error: 'invalid seq' }, 400);
      }
      if (typeof nonce !== 'string' || nonce.length < 1 || nonce.length > 64) {
        return json({ error: 'invalid nonce' }, 400);
      }
      if (typeof ciphertext !== 'string' || ciphertext.length < 1 || ciphertext.length > 200000) {
        return json({ error: 'invalid ciphertext' }, 400);
      }
      const res = await env.DB.prepare(
        'INSERT OR IGNORE INTO sync_batches (device_id, seq, nonce, ciphertext, created_at) VALUES (?, ?, ?, ?, ?)'
      ).bind(deviceId, seq, nonce, ciphertext, new Date().toISOString()).run();
      return json({ ok: true, inserted: res.meta ? res.meta.changes : 0 }, 201);
    }

    return json({ error: 'method not allowed' }, 405);
  },
};
