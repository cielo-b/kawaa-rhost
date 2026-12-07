import { describe, expect, it } from 'vitest';

import {
  EVERYWHERE,
  grantsFrom,
  kindOf,
  levelsFor,
  newRow,
  pickKind,
  rowsFrom,
  rowsProblem,
  sitesOfKind,
} from './role-rows';

const noMill = () => false;

const SITES = [
  { id: 'a', type: 'washing_station', status: 'active' },
  { id: 'b', type: 'washing_station', status: 'inactive' },
  { id: 'c', type: 'collection_site', status: 'active' },
  { id: 'm', type: 'dry_mill', status: 'active' },
] as const;
const sites = [...SITES];

describe('role rows', () => {
  it('gathers a role’s sites of one type into one row', () => {
    expect(
      rowsFrom(
        [
          { code: 'auditor', facility_id: 'a' },
          { code: 'auditor', facility_id: 'm' },
          { code: 'auditor', facility_id: 'b' },
          { code: 'accountant', facility_id: 'a' },
        ],
        sites,
      ),
    ).toEqual([
      { roleCode: 'auditor', places: ['a', 'b'] },
      { roleCode: 'auditor', places: ['m'] },
      { roleCode: 'accountant', places: ['a'] },
    ]);
  });

  it('treats a role held everywhere as covering its sites', () => {
    expect(
      rowsFrom(
        [
          { code: 'auditor', facility_id: 'a' },
          { code: 'auditor', facility_id: null },
          { code: 'auditor', facility_id: 'm' },
        ],
        sites,
      ),
    ).toEqual([{ roleCode: 'auditor', places: [EVERYWHERE] }]);
  });

  it('gives one grant for each station, and none for a row with no role', () => {
    expect(
      grantsFrom([
        { roleCode: 'station_storekeeper', places: ['a', 'b'] },
        { roleCode: 'auditor', places: [EVERYWHERE] },
        newRow(),
      ]),
    ).toEqual([
      { role_code: 'station_storekeeper', facility_id: 'a' },
      { role_code: 'station_storekeeper', facility_id: 'b' },
      { role_code: 'auditor' },
    ]);
  });

  it('asks where a role applies before it is saved', () => {
    expect(rowsProblem([newRow('auditor')], noMill)).toMatch(/where each role applies/);
    expect(rowsProblem([pickKind('auditor', 'organization', sites)], noMill)).toBeNull();
    expect(rowsProblem([newRow('mill')], () => true)).toMatch(/dry mill/);
    expect(rowsProblem([{ roleCode: 'mill', places: [EVERYWHERE] }], () => true)).toMatch(
      /dry mill/,
    );
  });

  it('refuses the same role twice at one place', () => {
    expect(
      rowsProblem(
        [
          { roleCode: 'station_storekeeper', places: ['a'] },
          { roleCode: 'station_storekeeper', places: ['a', 'b'] },
        ],
        noMill,
      ),
    ).toMatch(/listed twice/);
  });

  it('offers the active sites of a kind and anywhere already held', () => {
    expect(sitesOfKind(sites, 'washing_station', []).map((s) => s.id)).toEqual(['a']);
    expect(sitesOfKind(sites, 'washing_station', ['b']).map((s) => s.id)).toEqual(['a', 'b']);
  });

  it('offers the whole organization and each type of site there is', () => {
    expect(levelsFor(newRow(), sites)).toEqual([
      'organization',
      'washing_station',
      'collection_site',
      'dry_mill',
    ]);
    expect(levelsFor(newRow(), [])).toEqual(['organization']);
  });

  it('reads the kind from the site held, or the one picked before a site is', () => {
    expect(kindOf(newRow('auditor'), sites)).toBeUndefined();
    expect(kindOf({ roleCode: 'auditor', places: ['c'] }, sites)).toBe('collection_site');
    expect(kindOf({ roleCode: 'auditor', places: [], kind: 'dry_mill' }, sites)).toBe('dry_mill');
  });

  it('picks the only site of a level', () => {
    expect(pickKind('', 'dry_mill', sites).places).toEqual(['m']);
    expect(pickKind('', 'organization', sites).places).toEqual([EVERYWHERE]);
  });
});

describe('a station manager’s levels', () => {
  it('leaves out the whole organization', () => {
    const sites = [{ id: 'w', type: 'washing_station' as const, status: 'active' }];
    expect(levelsFor(newRow(), sites, false)).toEqual(['washing_station']);
  });
});
