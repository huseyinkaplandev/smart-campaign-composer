import type { CampaignContent } from './api/contract';

// The backend owns the list of variables (DECISIONS #12) and fills them for
// every recipient. The preview shows the same example recipient everywhere.
const EXAMPLES = [
  { placeholder: '{{first_name}}', label: 'ad', value: 'Ayşe' },
  { placeholder: '{{last_name}}', label: 'soyad', value: 'Yılmaz' },
  { placeholder: '{{city}}', label: 'şehir', value: 'İstanbul' },
];

const listFormat = new Intl.ListFormat('tr-TR', { type: 'conjunction' });

function fillExamples(template: string) {
  return template.replace(
    /\{\{[^{}]*\}\}/g,
    (variable) =>
      EXAMPLES.find((example) => example.placeholder === variable)?.value ?? variable
  );
}

function describeExamples(...templates: string[]) {
  const used = EXAMPLES.filter(({ placeholder }) =>
    templates.some((template) => template.includes(placeholder))
  );
  if (used.length === 0) {
    return null;
  }
  const values = listFormat.format(used.map(({ label, value }) => `${label} "${value}"`));
  return `Örnek ${values}. Her alıcıda kendi bilgisi yazılır.`;
}

export function previewContent({ sms, email }: CampaignContent) {
  return {
    sms: { body: fillExamples(sms.body), hint: describeExamples(sms.body) },
    email: {
      subject: fillExamples(email.subject),
      preheader: fillExamples(email.preheader),
      body: fillExamples(email.body),
      hint: describeExamples(email.subject, email.preheader, email.body),
    },
  };
}
