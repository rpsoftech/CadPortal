import { HttpEventType } from '@angular/common/http';
import { provideZonelessChangeDetection } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { MatDialog } from '@angular/material/dialog';
import { of } from 'rxjs';
import { describe, expect, it, vi } from 'vitest';
import { ExhibitionsApi, StallAsset } from '../../core/exhibitions-api';
import { StallAssetViewerComponent, StallAssetsComponent } from './stall-assets.component';

const group: StallAsset = {
  id: 1,
  title: 'Join our WhatsApp group',
  default: false,
  view_url: 'https://m/1',
};
const card: StallAsset = {
  id: 2,
  title: 'Save our contact',
  default: true,
  view_url: 'https://m/2',
};

async function mount(admin: boolean, list: StallAsset[] = [group, card]) {
  const api = {
    stallAssets: vi.fn(() => of(list)),
    addStallAsset: vi.fn(() => of({ type: HttpEventType.Response, body: group })),
    deleteStallAsset: vi.fn(() => of({})),
  };
  const dialog = { open: vi.fn() };
  TestBed.resetTestingModule();
  TestBed.configureTestingModule({
    imports: [StallAssetsComponent],
    providers: [
      provideZonelessChangeDetection(),
      { provide: ExhibitionsApi, useValue: api },
      { provide: MatDialog, useValue: dialog },
    ],
  });
  const f = TestBed.createComponent(StallAssetsComponent);
  f.componentRef.setInput('exhibitionId', 3);
  f.componentRef.setInput('canManage', admin);
  f.detectChanges();
  await f.whenStable();
  f.detectChanges();
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  return { f, api, dialog, c: f.componentInstance as any, el: f.nativeElement as HTMLElement };
}

describe('StallAssetsComponent', () => {
  it('shows each picture as a tile that opens it full screen', async () => {
    const { el, dialog } = await mount(false);
    expect(el.textContent).toContain('Join our WhatsApp group');
    expect(el.textContent).toContain('Save our contact');
    (el.querySelector('button[aria-label="Show Save our contact"]') as HTMLButtonElement).click();
    expect(dialog.open).toHaveBeenCalledWith(
      StallAssetViewerComponent,
      expect.objectContaining({ data: card }),
    );
  });

  it('gives reception no add or remove buttons', async () => {
    const { el } = await mount(false);
    expect(el.textContent).not.toContain('Add a picture');
    expect(el.textContent).not.toContain('Remove');
  });

  it('shows nothing to reception when there are no pictures', async () => {
    const { el } = await mount(false, []);
    expect(el.textContent?.trim()).toBe('');
  });

  it('lets an admin add a picture for every exhibition', async () => {
    const { c, api } = await mount(true);
    c.title.setValue('Chat with us');
    c.scope.setValue('all');
    const file = new File([new Uint8Array([137, 80, 78, 71])], 'qr.png', { type: 'image/png' });
    await c.add({ target: { files: [file], value: '' } });
    expect(api.addStallAsset).toHaveBeenCalledWith(0, 'Chat with us', expect.any(File));
  });

  it('asks once more before removing', async () => {
    const { c, api, f, el } = await mount(true);
    c.removing.set(1);
    f.detectChanges();
    expect(el.textContent).toContain('Yes, remove');
    c.remove(group);
    expect(api.deleteStallAsset).toHaveBeenCalledWith(1);
  });
});
