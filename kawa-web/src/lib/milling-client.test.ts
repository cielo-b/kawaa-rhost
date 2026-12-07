import { describe, expect, it } from 'vitest';

import { NO_CLIENT, clientFields, clientProblem } from './milling-client';

const stored = [{ id: '1', name: 'Dukunde', contact: null, work_address: null }];

describe('the client of a lot', () => {
  it('must be chosen, or named when new', () => {
    expect(clientProblem(NO_CLIENT, stored)).toContain('Choose a client');
    expect(clientProblem({ ...NO_CLIENT, isNew: true, name: ' ' }, stored)).toContain('Name');
    expect(clientProblem({ ...NO_CLIENT, name: 'Dukunde' }, stored)).toBe('');
    expect(clientProblem({ ...NO_CLIENT, isNew: true, name: 'Abahuje' }, stored)).toBe('');
  });

  it('is not added twice, whatever the capitals', () => {
    expect(clientProblem({ ...NO_CLIENT, isNew: true, name: ' dukunde ' }, stored)).toContain(
      'already stored',
    );
  });

  it('is sent trimmed, without blank details', () => {
    expect(
      clientFields({ isNew: true, name: ' Abahuje ', contact: ' ', address: ' Huye ' }),
    ).toEqual({ client_name: 'Abahuje', client_work_address: 'Huye' });
  });
});
