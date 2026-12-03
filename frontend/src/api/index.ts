import type { CampaignApi } from './contract';
import { createHttpApi } from './http-api';
import { createMockApi } from './mock-api';

export type ApiMode = 'mock' | 'http';

// Without VITE_API_MODE the dev server uses the mock; a production build never
// does, so a deployed page cannot show fake data by accident.
export function readApiMode(value: string | undefined, isProduction: boolean): ApiMode {
  if (value === undefined || value === '') {
    return isProduction ? 'http' : 'mock';
  }
  if (value === 'mock' || value === 'http') {
    return value;
  }
  throw new Error(`VITE_API_MODE must be mock or http, got '${value}'`);
}

export function createApi(mode: ApiMode): CampaignApi {
  return mode === 'http' ? createHttpApi() : createMockApi();
}
