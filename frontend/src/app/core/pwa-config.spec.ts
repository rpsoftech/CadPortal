import { describe, expect, it } from 'vitest';
import manifest from '../../../public/manifest.webmanifest' with { loader: 'text' };
import ngswConfig from '../../../ngsw-config.json';

/** Guards the installed-app setup against changes that would cache server data or break downloads. */
const ngsw = ngswConfig as {
  dataGroups?: unknown[];
  navigationUrls: string[];
  assetGroups: { resources: { files: string[] } }[];
};

describe('installed app setup', () => {
  it('never caches API answers', () => {
    expect(JSON.stringify(ngsw.assetGroups)).not.toContain('/api');
    expect(ngsw.dataGroups ?? []).toEqual([]);
    for (const g of ngsw.assetGroups)
      for (const f of g.resources.files) expect(f.startsWith('/api')).toBe(false);
  });

  it('lets API links and the health probe reach the server instead of the app shell', () => {
    expect(ngsw.navigationUrls).toContain('!/api/**');
    expect(ngsw.navigationUrls).toContain('!/healthz');
  });

  it('has a manifest with the icons an install needs', () => {
    const m = JSON.parse(manifest) as {
      display: string;
      start_url: string;
      icons: { sizes: string; purpose: string }[];
    };
    expect(m.display).toBe('standalone');
    expect(m.start_url).toBe('/');
    expect(m.icons.some((i) => i.sizes === '192x192')).toBe(true);
    expect(m.icons.some((i) => i.sizes === '512x512' && i.purpose === 'any')).toBe(true);
    expect(m.icons.some((i) => i.purpose === 'maskable')).toBe(true);
  });
});
