const numberFormat = new Intl.NumberFormat('tr-TR');

export function formatNumber(value: number) {
  return numberFormat.format(value);
}

const dateTimeFormat = new Intl.DateTimeFormat('tr-TR', {
  day: 'numeric',
  month: 'short',
  hour: '2-digit',
  minute: '2-digit',
});

export function formatDateTime(value: string) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '' : dateTimeFormat.format(date);
}

// Rounds down, so 100 always means complete.
export function toPercent(part: number, total: number) {
  return total <= 0 ? 0 : Math.min(100, Math.floor((part * 100) / total));
}
