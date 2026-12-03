import { onScopeDispose, ref, shallowReadonly, shallowRef } from 'vue';
import { POLL_INTERVAL_MS } from '../api/contract';
import type { CampaignApi, RecentCampaign } from '../api/contract';

// The list is read again on demand, and on its own while a campaign in it is
// being sent.
export function useRecentCampaigns(api: CampaignApi) {
  const recentCampaigns = shallowRef<RecentCampaign[]>([]);
  const isUnavailable = ref(false);

  // Only the answer of the latest read counts.
  let latestRead = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;

  async function refresh() {
    clearTimeout(timer);
    latestRead += 1;
    const read = latestRead;
    try {
      const { campaigns } = await api.listRecentCampaigns();
      if (read !== latestRead) {
        return;
      }
      recentCampaigns.value = campaigns;
      isUnavailable.value = false;
    } catch {
      if (read !== latestRead) {
        return;
      }
      isUnavailable.value = true;
    }
    if (recentCampaigns.value.some(({ status }) => status === 'sending')) {
      timer = setTimeout(() => void refresh(), POLL_INTERVAL_MS);
    }
  }

  onScopeDispose(() => {
    latestRead += 1;
    clearTimeout(timer);
  });

  return {
    recentCampaigns: shallowReadonly(recentCampaigns),
    isUnavailable: shallowReadonly(isUnavailable),
    refresh,
  };
}
