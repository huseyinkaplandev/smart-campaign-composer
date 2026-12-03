import { describe, expect, it } from 'vitest';
import { previewContent } from './content-preview';

const email = { subject: 'Konu', preheader: 'Ön başlık', body: 'Gövde' };

describe('previewContent', () => {
  it('shows an example recipient and says that it changes', () => {
    const preview = previewContent({
      sms: { body: 'Merhaba {{first_name}} {{last_name}}, {{city}} için. {{first_name}}!' },
      email: { ...email, subject: '{{first_name}}, sepetiniz' },
    });
    expect(preview.sms.body).toBe('Merhaba Ayşe Yılmaz, İstanbul için. Ayşe!');
    expect(preview.sms.hint).toBe(
      'Örnek ad "Ayşe", soyad "Yılmaz" ve şehir "İstanbul". Her alıcıda kendi bilgisi yazılır.'
    );
    expect(preview.email.subject).toBe('Ayşe, sepetiniz');
    expect(preview.email.hint).toBe('Örnek ad "Ayşe". Her alıcıda kendi bilgisi yazılır.');
  });

  it('has no hint without a placeholder', () => {
    const preview = previewContent({ sms: { body: 'Merhaba' }, email });
    expect(preview.sms).toEqual({ body: 'Merhaba', hint: null });
    expect(preview.email).toEqual({ ...email, hint: null });
  });

  it('leaves an unknown placeholder as it is', () => {
    const preview = previewContent({ sms: { body: '{{age}} {first_name} {{ city }}' }, email });
    expect(preview.sms).toEqual({ body: '{{age}} {first_name} {{ city }}', hint: null });
  });
});
