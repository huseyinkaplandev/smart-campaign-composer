const CAMPAIGN_PARAMETER = 'campaign';
const VIEW_PARAMETER = 'view';
const HISTORY_VIEW = 'campaigns';

// The campaign and the view in the address, so a refresh opens them again.
export interface PageAddress {
  campaignId: number | null;
  isHistoryOpen: boolean;
}

export function readAddress(): PageAddress {
  const parameters = new URLSearchParams(window.location.search);
  const text = parameters.get(CAMPAIGN_PARAMETER) ?? '';
  const campaignId = Number(text);
  return {
    campaignId: /^[1-9]\d*$/.test(text) && Number.isSafeInteger(campaignId) ? campaignId : null,
    isHistoryOpen: parameters.get(VIEW_PARAMETER) === HISTORY_VIEW,
  };
}

export function hrefOf({ campaignId, isHistoryOpen }: PageAddress) {
  const address = new URL(window.location.href);
  address.hash = '';
  address.searchParams.delete(CAMPAIGN_PARAMETER);
  address.searchParams.delete(VIEW_PARAMETER);
  if (campaignId !== null) {
    address.searchParams.set(CAMPAIGN_PARAMETER, `${campaignId}`);
  }
  if (isHistoryOpen) {
    address.searchParams.set(VIEW_PARAMETER, HISTORY_VIEW);
  }
  return address.href;
}

// A new view is a page the browser can go back from; another campaign in the
// same view is not.
export function writeAddress(next: PageAddress) {
  const current = readAddress();
  if (next.isHistoryOpen !== current.isHistoryOpen) {
    window.history.pushState(null, '', hrefOf(next));
  } else if (next.campaignId !== current.campaignId) {
    window.history.replaceState(window.history.state, '', hrefOf(next));
  }
}
