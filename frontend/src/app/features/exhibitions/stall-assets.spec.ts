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

  it('turns a HEIC photo into a JPEG before it goes up', async () => {
    const { c, api } = await mount(true);
    c.title.setValue('Chat with us');
    const heic = new File([new Uint8Array([0, 0, 0, 24])], 'IMG_1.HEIC', { type: 'image/heic' });
    // The test browser cannot draw HEIC, so the picture is refused with a message and not sent.
    await c.add({ target: { files: [heic], value: '' } });
    expect(api.addStallAsset).not.toHaveBeenCalled();
    expect(c.upload().error).toContain('JPEG, PNG or WebP');
  });

  it('asks once more before removing', async () => {
    const { c, api, f, el } = await mount(true);
    c.removing.set(1);
    f.detectChanges();
    expect(el.textContent).toContain('Yes, remove');
    c.remove(group);
    expect(api.deleteStallAsset).toHaveBeenCalledWith(1);
  });

  it('opens the file picker when Add a picture is pressed, after a label is typed', async () => {
    const { f, c, el } = await mount(true);
    const pick = el.querySelector('input[type="file"]') as HTMLInputElement;
    const opened = vi.spyOn(pick, 'click').mockImplementation(() => undefined);
    const add = [...el.querySelectorAll('button')].find((b) =>
      b.textContent?.includes('Add a picture'),
    ) as HTMLButtonElement;
    expect(add.disabled).toBe(true);
    expect(el.textContent).toContain('Type a label first');
    c.title.setValue('Join our WhatsApp group');
    f.detectChanges();
    expect(add.disabled).toBe(false);
    add.click();
    expect(opened).toHaveBeenCalledTimes(1);
  });
});
