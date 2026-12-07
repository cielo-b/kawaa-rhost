'use client';

import { Button } from '@/components/ui/button';
import { downloadCsv } from '@/lib/csv';

/** Takes what is on screen away: as a spreadsheet, or through the browser's print window as a PDF. */
export function ExportButtons({ name, rows }: { name: string; rows: () => string[][] }) {
  return (
    <div className="flex flex-wrap gap-2 print:hidden">
      <Button variant="secondary" size="sm" onPress={() => downloadCsv(name, rows())}>
        Download for Excel (CSV)
      </Button>
      <Button variant="secondary" size="sm" onPress={() => window.print()}>
        Print or save as PDF
      </Button>
    </div>
  );
}
