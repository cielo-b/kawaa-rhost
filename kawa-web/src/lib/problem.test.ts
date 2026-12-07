import { describe, expect, it } from 'vitest';

import { ApiError, NetworkError, errorMessage, toApiError } from './problem';

describe('toApiError', () => {
  it('keeps the API problem details, so screens can branch on the code', () => {
    const e = toApiError({
      status: 422,
      statusText: 'Unprocessable Entity',
      body: {
        code: 'possible_duplicate',
        detail: 'A similar farmer is already registered.',
        errors: [{ field: 'full_name', message: 'too similar' }],
        request_id: 'req-1',
      },
    });
    expect(e).toBeInstanceOf(ApiError);
    const api = e as ApiError;
    expect(api.status).toBe(422);
    expect(api.code).toBe('possible_duplicate');
    expect(api.message).toBe('A similar farmer is already registered.');
    expect(api.fieldMessage('full_name')).toBe('too similar');
    expect(api.fieldMessage('phone')).toBeNull();
    expect(api.requestId).toBe('req-1');
  });

  it('reports an unreachable server separately from a refusal', () => {
    // The fetch client uses status 0 when no HTTP answer came back at all.
    const e = toApiError({ status: 0 });
    expect(e).toBeInstanceOf(NetworkError);
    expect(errorMessage(e)).toContain('Cannot reach the server');
  });

  it('falls back to a stable code when the body is not problem details', () => {
    const e = toApiError({
      status: 502,
      statusText: 'Bad Gateway',
      body: '<html>nginx</html>',
    }) as ApiError;
    expect(e.code).toBe('http_502');
    expect(e.message).toBe('Bad Gateway');
    expect(e.fields).toEqual([]);
  });
});
