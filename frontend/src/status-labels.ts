import type { CampaignStatus } from './api/contract';

export const STATUS_LABELS: Record<CampaignStatus, string> = {
  draft: 'Taslak',
  audience_ready: 'Kitle hazır',
  content_ready: 'Onay bekliyor',
  sending: 'Gönderiliyor',
  completed: 'Tamamlandı',
  failed: 'Başarısız',
};
