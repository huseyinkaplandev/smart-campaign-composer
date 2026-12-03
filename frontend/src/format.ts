const numberFormat = new Intl.NumberFormat('tr-TR');

export function formatNumber(value: number) {
  return numberFormat.format(value);
}
