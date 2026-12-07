import type { MillingClient } from './models';

/** Whose coffee is being received: a stored client, or a new one being entered. */
export interface ClientEntry {
  isNew: boolean;
  name: string;
  contact: string;
  address: string;
}

export const NO_CLIENT: ClientEntry = { isNew: false, name: '', contact: '', address: '' };

/** The stored client of that name, whatever the capitals, which is how the API tells them apart. */
export function storedClient(clients: MillingClient[], name: string): MillingClient | undefined {
  const key = name.trim().toLowerCase();
  return clients.find((c) => c.name.toLowerCase() === key);
}

/** What is wrong with the entry, or '' when it can be sent. */
export function clientProblem(entry: ClientEntry, clients: MillingClient[]): string {
  if (!entry.isNew) return entry.name ? '' : 'Choose a client, or press New client.';
  if (!entry.name.trim()) return 'Name the new client.';
  const known = storedClient(clients, entry.name);
  return known ? `${known.name} is already stored. Choose them from the list.` : '';
}

/** The client's part of a lot being received. Blank details are left out. */
export function clientFields(entry: ClientEntry) {
  const contact = entry.contact.trim();
  const address = entry.address.trim();
  return {
    client_name: entry.name.trim(),
    ...(contact ? { client_contact: contact } : {}),
    ...(address ? { client_work_address: address } : {}),
  };
}
