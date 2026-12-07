/** The regulator's figures as rows for a spreadsheet. Numbers are left bare so they can be summed. */
import type { OversightReport, OversightSummaryRow } from './models';
import { formLabel, siteTypeLabel, warningText } from './oversight';

/** One cooperative's report, section by section. Only the cards the reader was given are written. */
export function reportRows(report: OversightReport, heading: string[]): string[][] {
  const rows: string[][] = [
    heading,
    ['Currency', report.currency],
    ['Made on', report.generated_at],
  ];
  const section = (title: string, ...lines: string[][]) => rows.push([], [title], ...lines);

  section(
    'To look into',
    ...(report.warnings.length === 0
      ? [['Nothing found']]
      : report.warnings.map((w) => [warningText(w, report.currency)])),
  );
  const pay = report.farmer_payments;
  if (pay) {
    section(
      'Farmer payments',
      ['Coffee bought', pay.bought],
      ['Paid for it', pay.paid],
      ['Still owed', pay.owed],
      ['Farmers waiting', String(pay.farmers_owed)],
      ['Oldest owed from', pay.oldest_owed_on ?? ''],
      ['Second payments paid', pay.second_payments],
      ...pay.average_prices.map((p) => [
        `Average paid per kg, ${formLabel(p.coffee_form)}`,
        p.price_per_kg,
      ]),
    );
  }
  const workers = report.workers;
  if (workers) {
    section(
      'Daily workers',
      ['Paid', workers.paid],
      ['Still owed', workers.owed],
      ['Workers waiting', String(workers.workers_owed)],
      ['Oldest owed from', workers.oldest_owed_on ?? ''],
    );
  }
  if (report.coffee) {
    section(
      'Coffee by grade (kg)',
      [
        'Form',
        'Grade',
        'Bought from farmers',
        'Paid for it',
        'Processed or added',
        'Sold',
        'In stock',
      ],
      ...report.coffee.map((c) => [
        formLabel(c.coffee_form),
        c.grade_name ?? 'Not by grade',
        c.bought_kg,
        c.bought_amount,
        c.added_kg,
        c.sold_kg,
        c.stock_kg,
      ]),
      ['Deliveries from farmers', String(report.deliveries ?? 0)],
    );
  }
  const books = report.finance;
  if (books) {
    section(
      'Finance',
      ['Coffee sales', books.sales_income],
      ['Other income', books.other_income],
      ['Coffee bought', books.coffee_bought],
      ['Expenses and costs', books.costs],
      ['Income less spending (stock not counted back)', books.result],
      ['Cash box', books.cash],
      ['Bank', books.bank],
      ['Mobile money', books.mobile_money],
      ['Loans to repay', books.loans],
      ['Owed by buyers', books.owed_by_buyers],
    );
    section(
      'Loans still owed',
      ['Lender', 'Borrowed', 'Still owed', 'Due', 'Overdue'],
      ...books.loan_list.map((l) => [
        l.lender,
        l.principal,
        l.outstanding,
        l.due_on ?? '',
        l.overdue ? 'Yes' : 'No',
      ]),
    );
    section('Top five expenses', ...books.top_expenses.map((e) => [e.category, e.amount]));
  }
  const buyers = report.buyers;
  if (buyers) {
    section(
      'Buyers',
      ['Buyer', 'Kg', 'Sold', 'Paid', 'Owed', 'Overdue', 'Advances'],
      ...[...buyers.items, { ...buyers.total, buyer: 'Total' }].map((b) => [
        b.buyer,
        b.kg,
        b.sold,
        b.paid,
        b.owed,
        b.overdue,
        b.advances_held,
      ]),
    );
  }
  const m = report.members;
  if (m) {
    section(
      'Members and farmers',
      ['Farmers registered', String(m.total)],
      ['Members', String(m.members)],
      ['Not members', String(m.non_members)],
      ['Applied to join', String(m.applicants)],
      ['Women', String(m.women)],
      ['Men', String(m.men)],
      ['Other or not said', String(m.other_gender)],
      ['Delivered coffee', String(m.delivering)],
    );
  }
  if (report.structure) {
    section(
      'Structure',
      ...report.structure.sites.map((s) => [siteTypeLabel(s.type), String(s.count)]),
      ['Active agents', String(report.structure.agents)],
    );
  }
  return rows;
}

/** The overview of every cooperative. A figure the reader may not see is left blank. */
export function summaryRows(items: OversightSummaryRow[]): string[][] {
  return [
    [
      'Cooperative',
      'Code',
      'District',
      'Season',
      'Warnings',
      'What to look into',
      'Coffee bought (kg)',
      'Owed to farmers',
      'Owed to workers',
      'Overdue from buyers',
      'Loans',
      'Farmers',
      'Currency',
    ],
    ...items.map((r) => [
      r.name,
      r.code,
      r.district ?? '',
      r.season_name ?? '',
      String(r.warnings.length),
      r.warnings.map((w) => warningText(w, r.currency)).join(' '),
      r.bought_kg ?? '',
      r.farmers_owed ?? '',
      r.workers_owed ?? '',
      r.buyers_overdue ?? '',
      r.loans ?? '',
      r.farmers === null ? '' : String(r.farmers),
      r.currency,
    ]),
  ];
}
