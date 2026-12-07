'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner, Empty, Loading, Tag } from '@/components/ui/layout';
import { Modal, ModalBody } from '@/components/ui/modal';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { maxLength, required, useForm } from '@/lib/form';
import type { DryMillScreen } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import type { Resource } from '@/lib/resource';

/** The screens green coffee is sorted into, which the dry mill registers itself. */
export function Screens({
  mayRecord,
  screens,
}: {
  mayRecord: boolean;
  /** Read by the page, which also needs to know whether any screen is registered. */
  screens: Resource<DryMillScreen[]>;
}) {
  /** The form open: 'new' to register one, or the screen being edited. */
  const [editing, setEditing] = useState<DryMillScreen | 'new' | null>(null);
  const [failure, setFailure] = useState('');

  const toggle = async (s: DryMillScreen) => {
    setFailure('');
    try {
      await api.patch<DryMillScreen>(`/dry-mill/screens/${s.id}`, {
        status: s.status === 'active' ? 'inactive' : 'active',
      });
      screens.reload();
    } catch (e) {
      setFailure(errorMessage(e));
    }
  };

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-muted">
          The sizes green coffee is sorted into. A milling is recorded by screen.
        </p>
        {mayRecord ? (
          <Button variant="secondary" onPress={() => setEditing('new')}>
            Register a screen
          </Button>
        ) : null}
      </div>
      {failure ? <Banner kind="danger">{failure}</Banner> : null}
      {screens.isLoading ? (
        <Loading />
      ) : screens.error ? (
        <Banner kind="danger">{errorMessage(screens.error)}</Banner>
      ) : screens.value.length === 0 ? (
        <Empty
          title="No screen registered"
          hint="Register the screens before recording a milling."
        />
      ) : (
        <Table caption="Screens">
          <thead>
            <tr>
              {['Screen', 'Code', 'Status'].map((h) => (
                <th key={h} scope="col" className={TH}>
                  {h}
                </th>
              ))}
              {mayRecord ? (
                <th scope="col" className={TH}>
                  <span className="sr-only">Change</span>
                </th>
              ) : null}
            </tr>
          </thead>
          <tbody>
            {screens.value.map((s) => (
              <tr key={s.id}>
                <th scope="row" className={`${TD} font-medium`}>
                  {s.name}
                </th>
                <td className={TD}>{s.code}</td>
                <td className={TD}>
                  <Tag kind={s.status === 'active' ? 'ok' : 'warn'}>
                    {s.status === 'active' ? 'In use' : 'Not in use'}
                  </Tag>
                </td>
                {mayRecord ? (
                  <td className={`${TD} text-right whitespace-nowrap`}>
                    <Button variant="ghost" size="sm" onPress={() => setEditing(s)}>
                      Edit<span className="sr-only"> {s.name}</span>
                    </Button>{' '}
                    <Button variant="ghost" size="sm" onPress={() => void toggle(s)}>
                      {s.status === 'active' ? 'Stop using' : 'Use again'}
                      <span className="sr-only"> {s.name}</span>
                    </Button>
                  </td>
                ) : null}
              </tr>
            ))}
          </tbody>
        </Table>
      )}
      {editing ? (
        <ScreenForm
          {...(editing === 'new' ? {} : { screen: editing })}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null);
            screens.reload();
          }}
        />
      ) : null}
    </div>
  );
}

function ScreenForm({
  screen,
  onClose,
  onSaved,
}: {
  /** Left out to register a new one. */
  screen?: DryMillScreen;
  onClose: () => void;
  onSaved: () => void;
}) {
  const title = screen ? `Edit ${screen.name}` : 'Register a screen';
  const [failure, setFailure] = useState('');
  const form = useForm({
    initial: { name: screen?.name ?? '', code: screen?.code ?? '' },
    rules: {
      name: [required('Name the screen.'), maxLength(100)],
      code: [required('Give it a short code.'), maxLength(32)],
    },
    onSubmit: async (v) => {
      setFailure('');
      try {
        const body = { name: v.name.trim(), code: v.code.trim() };
        if (screen) await api.patch<DryMillScreen>(`/dry-mill/screens/${screen.id}`, body);
        else await api.post<DryMillScreen>('/dry-mill/screens', body);
        onSaved();
      } catch (e) {
        setFailure(errorMessage(e));
      }
    },
  });
  return (
    <Modal label={title} onClose={onClose} error={failure} size="md">
      <ModalBody title={title}>
        <form onSubmit={form.submit} noValidate className="flex flex-col gap-4">
          <TextField field={form.field('name')} label="Name" placeholder="Screen 15+" />
          <TextField field={form.field('code')} label="Code" placeholder="SC15" />
          <div className="flex gap-2">
            <Button type="submit" busy={form.submitting}>
              Save
            </Button>
            <Button variant="ghost" onPress={onClose}>
              Cancel
            </Button>
          </div>
        </form>
      </ModalBody>
    </Modal>
  );
}
