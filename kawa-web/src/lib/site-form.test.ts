import { describe, expect, it } from 'vitest';

import type { Branch, Facility } from './models';
import { belongsToStation, stationChoices } from './site-form';

const site = (type: string, name: string, branch: string | null, status = 'active') =>
  ({ id: name, type, name, branch_id: branch, status }) as Facility;

describe('site form', () => {
  it('asks which station only of sites that can belong to one', () => {
    expect(belongsToStation('collection_site')).toBe(true);
    expect(belongsToStation('washing_station')).toBe(false);
    expect(belongsToStation('dry_mill')).toBe(false);
  });

  it('lists each station by itself, saying which share their sites', () => {
    const sites = [
      site('washing_station', 'Mushubati', 'b1'),
      site('washing_station', 'Kabutare', 'b1'),
    ];
    expect(stationChoices(sites).map((c) => [c.name, c.branchId, c.sharedWith])).toEqual([
      ['Mushubati', 'b1', 'Kabutare'],
      ['Kabutare', 'b1', 'Mushubati'],
    ]);
  });

  it('lists the active stations, and keeps the branch a site is already in', () => {
    const sites = [
      site('washing_station', 'Mushubati', 'b1'),
      site('washing_station', 'Closed', 'b2', 'inactive'),
      site('collection_site', 'Kinigi', 'b1'),
    ];
    expect(stationChoices(sites).map((c) => c.name)).toEqual(['Mushubati']);
    expect(
      stationChoices(sites, 'b3', [{ id: 'b3', name: 'North' } as Branch]).map((c) => c.name),
    ).toEqual(['Mushubati', 'North']);
  });
});
