const PARAMETER = 'campaign';

// The campaign in the address, so a refresh opens it again.
export function readCampaignId() {
  const text = new URLSearchParams(window.location.search).get(PARAMETER) ?? '';
  const campaignId = Number(text);
  return /^[1-9]\d*$/.test(text) && Number.isSafeInteger(campaignId) ? campaignId : null;
}

export function writeCampaignId(campaignId: number | null) {
  const address = new URL(window.location.href);
  if (campaignId === null) {
    address.searchParams.delete(PARAMETER);
  } else {
    address.searchParams.set(PARAMETER, `${campaignId}`);
  }
  if (address.href !== window.location.href) {
    window.history.replaceState(window.history.state, '', address);
  }
}
