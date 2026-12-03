// Informational only (DECISIONS #10); the 160-character rule is enforced by
// the backend on the rendered message.

// GSM 03.38 default alphabet and its extension table.
const GSM_BASIC =
  '@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !"#¤%&\'()*+,-./0123456789:;<=>?' +
  '¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà';
const GSM_EXTENSION = '^{}\\[~]|€\f';

export interface SmsInfo {
  characters: number;
  encoding: 'GSM-7' | 'UCS-2';
  segments: number;
}

function countSegments(units: number, single: number, multipart: number) {
  if (units === 0) {
    return 0;
  }
  return units <= single ? 1 : Math.ceil(units / multipart);
}

export function describeSms(text: string): SmsInfo {
  const characters = [...text];
  const isGsm = characters.every(
    (character) => GSM_BASIC.includes(character) || GSM_EXTENSION.includes(character)
  );
  if (isGsm) {
    const septets = characters.reduce(
      (total, character) => total + (GSM_EXTENSION.includes(character) ? 2 : 1),
      0
    );
    return {
      characters: characters.length,
      encoding: 'GSM-7',
      segments: countSegments(septets, 160, 153),
    };
  }
  return {
    characters: characters.length,
    encoding: 'UCS-2',
    segments: countSegments(text.length, 70, 67),
  };
}
