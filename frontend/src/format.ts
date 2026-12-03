const numberFormat = new Intl.NumberFormat('tr-TR');

export function formatNumber(value: number) {
  return numberFormat.format(value);
}

// Rounds down, so 100 always means complete.
export function toPercent(part: number, total: number) {
  return total <= 0 ? 0 : Math.min(100, Math.floor((part * 100) / total));
}
