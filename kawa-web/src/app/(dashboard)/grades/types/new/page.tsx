'use client';

import { useRouter } from 'next/navigation';

import { CoffeeTypeForm } from '@/components/coffee-type-form';
import { Guard } from '@/components/guards';
import { LinkButton } from '@/components/ui/button';
import { Card, PageHeader } from '@/components/ui/layout';

export default function CoffeeTypeNewPage() {
  return (
    <Guard permissions={['grade.manage']}>
      <CoffeeTypeNew />
    </Guard>
  );
}

/**
 * A coffee type of its own, for the cooperative that takes on a second coffee.
 *
 * Most have one and never come here. It matters when a cooperative starts
 * buying Robusta beside its Arabica: the two are graded and priced separately,
 * so each needs its own grades, and a grade hangs off a type.
 */
function CoffeeTypeNew() {
  const router = useRouter();

  return (
    <>
      <PageHeader
        title="Add coffee type"
        subtitle="The coffee itself — Arabica, Robusta — not a grade of it. Each type is graded and priced separately."
      />

      <div className="max-w-2xl">
        <Card>
          <CoffeeTypeForm onCreated={() => router.push('/grades')} />
        </Card>
        <div className="mt-4">
          <LinkButton href="/grades" variant="ghost">
            Cancel
          </LinkButton>
        </div>
      </div>
    </>
  );
}
