'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';

import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

import { Guard } from '@/components/guards';
import { DryMillOption } from '@/components/dry-mill-option';
import { RegulatorAccessPicker, grantsOf, type AccessChoice } from '@/components/regulator-access';
import { SetPricesOption } from '@/components/set-prices-option';
import { Button, LinkButton } from '@/components/ui/button';
import { SelectField, TextField } from '@/components/ui/fields';
import { Banner, Card, PageHeader } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { email, minLength, required, useForm } from '@/lib/form';
import { ORGANIZATION_LEVELS, ORGANIZATION_TYPE_CHOICES, type Organization } from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';

export default function OrganizationNewPage() {
  return (
    <Guard adminTier>
      <OrganizationNew />
    </Guard>
  );
}

const INITIAL = {
  code: '',
  name: '',
  type: 'cooperative',
  level: 'private',
  district: '',
  sector: '',
  cell: '',
  contact_name: '',
  contact_phone: '',
  contact_email: '',
  admin_full_name: '',
  admin_phone: '',
  admin_email: '',
  admin_password: '',
  country_code: 'RW',
  timezone: 'Africa/Kigali',
  default_currency: 'RWF',
};

type Values = typeof INITIAL;

/**
 * The server names its own fields; the administrator arrives as "admin.phone",
 * which this form flattens to admin_phone.
 */
type StepId = 'organization' | 'access' | 'contact' | 'administrator' | 'settings';

const STEPS: { id: StepId; title: string; fields: (keyof Values)[] }[] = [
  {
    id: 'organization',
    title: 'Organization',
    fields: ['name', 'code', 'type', 'district', 'sector', 'cell'],
  },
  { id: 'access', title: 'Access', fields: [] },
  { id: 'contact', title: 'Contact', fields: ['contact_name', 'contact_phone', 'contact_email'] },
  {
    id: 'administrator',
    title: 'Administrator',
    fields: ['admin_full_name', 'admin_phone', 'admin_email', 'admin_password'],
  },
  { id: 'settings', title: 'Settings', fields: ['default_currency', 'country_code', 'timezone'] },
];

const SERVER_FIELDS: Record<string, keyof Values> = {
  code: 'code',
  name: 'name',
  type: 'type',
  level: 'level',
  district: 'district',
  sector: 'sector',
  cell: 'cell',
  contact_name: 'contact_name',
  contact_phone: 'contact_phone',
  contact_email: 'contact_email',
  country_code: 'country_code',
  timezone: 'timezone',
  default_currency: 'default_currency',
  'admin.full_name': 'admin_full_name',
  'admin.phone': 'admin_phone',
  'admin.email': 'admin_email',
  'admin.password': 'admin_password',
};

/**
 * Registers an organization and its first administrator.
 *
 * The administrator is created in the same request on purpose: a brand-new
 * organization has no member who could add one, so without it nobody could
 * ever sign in to it. This replaces the curl commands in the kawaa repo's
 * backend/README.md.
 */
function OrganizationNew() {
  const router = useRouter();
  const [failure, setFailure] = useState('');
  const [step, setStep] = useState(0);
  /** The server said the administrator's email or phone already belongs to somebody. */
  const [taken, setTaken] = useState(false);
  const [linkExisting, setLinkExisting] = useState(false);
  /** Cooperative id -> the kinds of data a regulator may see of it. */
  const [access, setAccess] = useState<AccessChoice>({});
  const [isRegulator, setIsRegulator] = useState(false);
  const [setsPrices, setSetsPrices] = useState(false);
  const [hasDryMill, setHasDryMill] = useState(false);
  const { isPlatformAdmin } = useSession();
  const cooperatives = useResource(
    async () =>
      (await api.items<Organization>('/organizations')).filter((o) => o.type === 'cooperative'),
    [] as Organization[],
    [],
  );
  const steps = STEPS.filter((s) => s.id !== 'access' || isRegulator);

  const form = useForm<Values>({
    initial: INITIAL,
    rules: {
      name: [required('Give the organization a name.')],
      code: [required('Give the organization a short code.')],
      type: [required()],
      level: [required()],
      contact_email: [email('That does not look like an email address.')],
      admin_full_name: [required("Enter the administrator's full name.")],
      admin_password: [
        required('Set a temporary password.'),
        minLength(8, 'Use at least 8 characters.'),
      ],
      admin_email: [email('That does not look like an email address.')],
    },
    onSubmit: async (v) => {
      setFailure('');
      if (!v.admin_phone.trim() && !v.admin_email.trim()) {
        setStep(steps.findIndex((s) => s.id === 'administrator'));
        return {
          kind: 'required',
          message: 'Give a phone number or an email so they can sign in.',
          field: 'admin_phone' as const,
        };
      }
      const text = (s: string) => s.trim() || undefined;
      try {
        await api.post<Organization>('/organizations', {
          code: v.code.trim(),
          name: v.name.trim(),
          type: v.type,
          level: v.level,
          ...(v.type === 'cooperative' && hasDryMill ? { has_dry_mill: true } : {}),
          district: text(v.district),
          sector: text(v.sector),
          cell: text(v.cell),
          contact_name: text(v.contact_name),
          contact_phone: text(v.contact_phone),
          contact_email: text(v.contact_email),
          country_code: text(v.country_code),
          timezone: text(v.timezone),
          default_currency: text(v.default_currency),
          ...(v.type === 'regulator'
            ? {
                regulator_access: grantsOf(access),
                ...(setsPrices ? { can_set_prices: true } : {}),
              }
            : {}),
          admin: {
            full_name: v.admin_full_name.trim(),
            password: v.admin_password,
            ...(linkExisting ? { link_existing: true } : {}),
            ...(v.admin_phone.trim() ? { phone: v.admin_phone.trim() } : {}),
            ...(v.admin_email.trim() ? { email: v.admin_email.trim() } : {}),
          },
        });
        router.push('/organizations');
        return;
      } catch (e) {
        if (e instanceof ApiError && e.code === 'user_exists') {
          setTaken(true);
          setStep(steps.findIndex((s) => s.id === 'administrator'));
          setFailure(errorMessage(e));
          return;
        }
        if (e instanceof ApiError && e.fields.length) {
          const unmapped = e.fields.filter((fe) => !SERVER_FIELDS[fe.field]);
          if (unmapped.length) {
            setFailure(unmapped.map((fe) => `${fe.field}: ${fe.message}`).join('\n'));
          }
          const first = e.fields.map((fe) => SERVER_FIELDS[fe.field]).find((f) => f !== undefined);
          const at = steps.findIndex((s) => first !== undefined && s.fields.includes(first));
          if (at >= 0) setStep(at);
          return e.fields
            .filter((fe) => SERVER_FIELDS[fe.field])
            .map((fe) => ({
              kind: 'server',
              message: fe.message,
              field: SERVER_FIELDS[fe.field]!,
            }));
        }
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  const current = steps[step]!;
  const last = step === steps.length - 1;
  // The type picks which steps exist, so keep it in step with the field.
  if ((form.values.type === 'regulator') !== isRegulator)
    setIsRegulator(form.values.type === 'regulator');

  const next = () => {
    const ok = form.validate(current.fields);
    if (!ok) return;
    if (current.id === 'access' && !Object.values(access).some((s) => s.length > 0)) {
      setFailure('Choose at least one cooperative and what the regulator may see of it.');
      return;
    }
    if (
      current.id === 'administrator' &&
      !form.values.admin_phone.trim() &&
      !form.values.admin_email.trim()
    ) {
      setFailure('Give a phone number or an email so the administrator can sign in.');
      return;
    }
    setFailure('');
    setStep(step + 1);
  };

  const back = () => {
    setFailure('');
    setStep(step - 1);
  };

  return (
    <>
      <PageHeader
        title="Add organization"
        subtitle="A cooperative, washing station, processor or exporter, with where it is, who to call, and its first administrator."
      />

      <ol className="mb-5 flex max-w-2xl gap-2" aria-label="Steps">
        {steps.map((s, i) => (
          <li
            key={s.title}
            aria-current={i === step ? 'step' : undefined}
            className={`flex flex-1 items-center gap-2 border-b-2 pb-2 text-sm ${
              i === step
                ? 'border-brand font-semibold text-ink'
                : i < step
                  ? 'border-brand text-ink'
                  : 'border-line text-muted'
            }`}
          >
            <span
              className={`flex h-6 w-6 shrink-0 items-center justify-center rounded-full text-xs ${
                i <= step ? 'bg-brand text-white' : 'border border-line'
              }`}
              aria-hidden="true"
            >
              {i < step ? '✓' : i + 1}
            </span>
            <span className="hidden sm:inline">{s.title}</span>
            <span className="sr-only sm:hidden">{s.title}</span>
          </li>
        ))}
      </ol>

      <form
        onSubmit={(e) => {
          if (!last) {
            e.preventDefault();
            next();
            return;
          }
          form.submit(e);
        }}
        className="flex max-w-2xl flex-col gap-5"
        noValidate
      >
        {current.id === 'organization' ? (
          <>
            <Card heading="Organization">
              <div className="grid gap-4 sm:grid-cols-2">
                <TextField
                  field={form.field('name')}
                  label="Name"
                  placeholder="Musanze Coffee Cooperative"
                />
                <TextField
                  field={form.field('code')}
                  label="Short code"
                  placeholder="MUSANZE-COOP"
                  hint="Letters, digits and dashes. It appears in reports and cannot be changed later."
                />
                <SelectField
                  field={form.field('type')}
                  label="Type"
                  options={ORGANIZATION_TYPE_CHOICES}
                />
                <SelectField
                  field={form.field('level')}
                  label="Level"
                  options={ORGANIZATION_LEVELS}
                />
                {isPlatformAdmin && form.values.type === 'cooperative' ? (
                  <div className="sm:col-span-2">
                    <DryMillOption checked={hasDryMill} onChange={setHasDryMill} />
                  </div>
                ) : null}
              </div>
            </Card>

            <Card heading="Location">
              <p className="mb-4 text-sm text-muted">
                The administrative units, as on a farmer&apos;s record. A site&apos;s exact position
                is recorded on the site itself.
              </p>
              <div className="grid gap-4 sm:grid-cols-3">
                <TextField field={form.field('district')} label="District" placeholder="Musanze" />
                <TextField field={form.field('sector')} label="Sector" placeholder="Kinigi" />
                <TextField field={form.field('cell')} label="Cell" placeholder="Nyabigoma" />
              </div>
            </Card>
          </>
        ) : null}

        {current.id === 'access' ? (
          <Card heading="What the regulator may see">
            <p className="mb-4 text-sm text-muted">
              Choose the cooperatives this regulator oversees, and for each one, which data it is
              allowed to view.
            </p>
            <RegulatorAccessPicker
              cooperatives={cooperatives.value}
              loading={cooperatives.isLoading}
              value={access}
              onChange={setAccess}
            />
            {isPlatformAdmin ? (
              <div className="mt-4">
                <SetPricesOption checked={setsPrices} onChange={setSetsPrices} />
              </div>
            ) : null}
          </Card>
        ) : null}

        {current.id === 'contact' ? (
          <Card heading="Contact">
            <p className="mb-4 text-sm text-muted">
              Who to call about this organization. Not a login — that is the administrator in the
              next step.
            </p>
            <div className="grid gap-4 sm:grid-cols-2">
              <TextField
                field={form.field('contact_name')}
                label="Contact person"
                placeholder="Jeanne Mukamana"
              />
              <TextField
                field={form.field('contact_phone')}
                label="Phone number"
                type="tel"
                inputMode="tel"
                placeholder="0788123456"
                hint="Stored in international form."
              />
              <TextField
                field={form.field('contact_email')}
                label="Email"
                type="email"
                placeholder="office@coop.rw"
              />
            </div>
          </Card>
        ) : null}

        {current.id === 'administrator' ? (
          <Card heading="First administrator">
            <p className="mb-4 text-sm text-muted">
              {form.values.type === 'regulator'
                ? 'They will manage the regulator’s people and roles.'
                : 'They become the Org Admin: they add the users and give them their roles. Their first one is usually the Director, who then adds the sites.'}{' '}
              Give an email or a phone number — whichever they will sign in with.
            </p>
            <div className="grid gap-4 sm:grid-cols-2">
              <TextField
                field={form.field('admin_full_name')}
                label="Full name"
                placeholder="Jeanne Mukamana"
              />
              <TextField
                field={form.field('admin_phone')}
                label="Phone number"
                type="tel"
                placeholder="0788123456"
              />
              <TextField
                field={form.field('admin_email')}
                label="Email"
                type="email"
                placeholder="admin@coop.rw"
              />
              <TextField
                field={form.field('admin_password')}
                label="Temporary password"
                type="password"
                hint="At least 8 characters. Tell them to change it after signing in."
              />
            </div>
            {taken ? (
              <label className="mt-4 flex items-start gap-2 text-sm">
                <input
                  type="checkbox"
                  className="mt-1"
                  checked={linkExisting}
                  onChange={(e) => setLinkExisting(e.target.checked)}
                />
                <span>
                  <span className="text-ink">
                    This person already has an account — appoint them
                  </span>
                  <span className="block text-xs text-muted">
                    Their name and password stay as they are; the ones typed here are ignored.
                  </span>
                </span>
              </label>
            ) : null}
          </Card>
        ) : null}

        {current.id === 'settings' ? (
          <Card heading="Settings">
            <p className="mb-4 text-sm text-muted">
              These suit Rwanda; change them only if this organization works elsewhere.
            </p>
            <div className="grid gap-4 sm:grid-cols-3">
              <TextField
                field={form.field('default_currency')}
                label="Currency"
                placeholder="RWF"
                hint="Three letters."
              />
              <TextField
                field={form.field('country_code')}
                label="Country"
                placeholder="RW"
                hint="Two letters."
              />
              <TextField
                field={form.field('timezone')}
                label="Time zone"
                placeholder="Africa/Kigali"
              />
            </div>
          </Card>
        ) : null}

        {failure ? <Banner kind="danger">{failure}</Banner> : null}

        <div className="flex gap-2">
          {step > 0 ? (
            <Button type="button" variant="secondary" onPress={back}>
              Back
            </Button>
          ) : null}
          {last ? (
            <Button type="submit" busy={form.submitting}>
              Create organization
            </Button>
          ) : (
            <Button type="submit">Next</Button>
          )}
          <LinkButton href="/organizations" variant="ghost">
            Cancel
          </LinkButton>
        </div>
      </form>
    </>
  );
}
