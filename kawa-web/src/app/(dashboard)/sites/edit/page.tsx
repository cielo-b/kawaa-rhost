'use client';

import { useRouter } from 'next/navigation';

import { Guard } from '@/components/guards';
import { LinkButton } from '@/components/ui/button';
import { Banner, Card, Loading, PageHeader } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { FACILITY_TYPES, labelFor, type Branch, type Facility } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useQueryParam } from '@/lib/query-param';
import { useResource } from '@/lib/resource';
import { siteHome, stationChoices } from '@/lib/site-form';

import { EditSiteForm } from '../edit-site-form';

export default function SiteEditPage() {
  return (
    <Guard permissions={['facility.manage']}>
      <SiteEdit />
    </Guard>
  );
}

/**
 * Waits for the site before opening the form, so every field starts on what is
 * saved: `useForm` takes its values once, when it mounts.
 */
function SiteEdit() {
  const id = useQueryParam('id');
  const router = useRouter();

  const facilities = useResource<Facility[]>(
    () => (id ? api.all<Facility>('/facilities') : Promise.resolve([])),
    [],
    [id],
  );
  const branches = useResource<Branch[]>(() => api.items<Branch>('/branches'), [], []);

  if (!id) {
    return (
      <>
        <PageHeader title="Edit site" />
        <Banner kind="warn">No site was chosen.</Banner>
        <div className="mt-4">
          <LinkButton href="/sites" variant="ghost">
            Back to sites
          </LinkButton>
        </div>
      </>
    );
  }

  if (facilities.isLoading || branches.isLoading) return <Loading label="Loading site…" />;
  if (facilities.error) return <Banner kind="danger">{errorMessage(facilities.error)}</Banner>;

  const site = facilities.value.find((f) => f.id === id);
  if (!site) return <Banner kind="warn">This site was not found.</Banner>;

  const home = siteHome(site.type);
  const back = () => router.push(home.href);

  return (
    <>
      <PageHeader
        title={site.name}
        subtitle={`${labelFor(FACILITY_TYPES, site.type)} · ${site.code}`}
      />
      <div className="max-w-2xl">
        <Card>
          <EditSiteForm
            site={site}
            stations={stationChoices(facilities.value, site.branch_id ?? '', branches.value)}
            onCancel={back}
            onSaved={back}
          />
        </Card>
      </div>
    </>
  );
}
