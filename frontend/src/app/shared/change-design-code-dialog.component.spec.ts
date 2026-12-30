import { provideZonelessChangeDetection } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';
import { of } from 'rxjs';
import { describe, expect, it, vi } from 'vitest';
import { ApiService } from '../core/api.service';
import { ChangeDesignCodeDialogComponent } from './change-design-code-dialog.component';

describe('ChangeDesignCodeDialogComponent', () => {
  it('sends the new number and closes with it', async () => {
    const change = vi.fn(() =>
      of({
        design: { id: 4, code: 'Lakshmi-2-1' },
        old_code: 'Lakshmiji-1-1',
        variations_renamed: 1,
        order_lines_moved: 3,
      }),
    );
    const close = vi.fn();
    TestBed.configureTestingModule({
      providers: [
        provideZonelessChangeDetection(),
        { provide: ApiService, useValue: { changeDesignCode: change } },
        { provide: MatDialogRef, useValue: { close } },
        {
          provide: MAT_DIALOG_DATA,
          useValue: { designId: 4, code: 'Lakshmiji-1-1', variations: 1 },
        },
      ],
    });
    const f = TestBed.createComponent(ChangeDesignCodeDialogComponent);
    f.detectChanges();
    const el = f.nativeElement as HTMLElement;
    expect(el.textContent).toContain('Lakshmiji-1-1 keeps finding this design');
    expect(el.textContent).toContain('Tags already printed');
    const input = el.querySelector('input')!;
    input.value = ' Lakshmi-2-1 ';
    input.dispatchEvent(new Event('input'));
    el.querySelector('form')!.dispatchEvent(new Event('submit'));
    expect(change).toHaveBeenCalledWith(4, 'Lakshmi-2-1');
    expect(close).toHaveBeenCalledWith({ code: 'Lakshmi-2-1', orderLines: 3 });
  });
});
