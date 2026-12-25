import { Component, inject } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { MatButtonModule } from '@angular/material/button';
import { MatDialog } from '@angular/material/dialog';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { Router, RouterLink } from '@angular/router';
import { AuthService } from '../../core/auth.service';
import { Exhibition, ExhibitionsApi } from '../../core/exhibitions-api';
import { ExhibitionDialogComponent } from './exhibition-dialog.component';

/** Exhibitions, newest first. Admins add them; stall staff open one to take visitors and orders. */
@Component({
  selector: 'app-exhibitions',
  imports: [RouterLink, MatButtonModule, MatProgressBarModule],
  template: `
    <div class="page">
      <div class="row head">
        <h1>Exhibitions</h1>
        <span class="spacer"></span>
        <a matButton routerLink="/customers">Customer list</a>
        @if (auth.isAdmin()) {
          <button matButton="filled" (click)="create()">New exhibition</button>
        }
      </div>
      @if (list.isLoading()) {
        <mat-progress-bar mode="indeterminate" aria-label="Loading exhibitions" />
      }
      @if (list.error()) {
        <div class="error-box" role="alert">Could not load the exhibitions.</div>
      }
      @if (list.value(); as rows) {
        @if (rows.length === 0) {
          <p class="muted">
            No exhibitions yet.
            @if (auth.isAdmin()) {
              Add one with “New exhibition”.
            } @else {
              An admin adds them.
            }
          </p>
        } @else {
          <table class="plain stack" aria-label="Exhibitions">
            <thead>
              <tr>
                <th>Name</th>
                <th>Dates</th>
                <th>Place</th>
                <th class="num">Visitors</th>
                <th class="num">Orders</th>
                <th>Form</th>
              </tr>
            </thead>
            <tbody>
              @for (e of rows; track e.id) {
                <tr>
                  <td data-label="Name">
                    <a [routerLink]="['/exhibitions', e.id]">{{ e.name }}</a>
                  </td>
                  <td data-label="Dates">
                    {{ e.starts_on }}{{ e.ends_on !== e.starts_on ? ' to ' + e.ends_on : '' }}
                  </td>
                  <td data-label="Place">{{ e.place }}</td>
                  <td data-label="Visitors" class="num">{{ e.visitors }}</td>
                  <td data-label="Orders" class="num">{{ e.orders }}</td>
                  <td data-label="Form">{{ e.form_open ? 'open' : 'closed' }}</td>
                </tr>
              }
            </tbody>
          </table>
        }
      }
    </div>
  `,
  styles: `
    .head h1 {
      margin: 0;
    }
    .spacer {
      flex: 1;
    }
    .num {
      text-align: right;
    }
  `,
})
export class ExhibitionsComponent {
  protected readonly auth = inject(AuthService);
  private readonly api = inject(ExhibitionsApi);
  private readonly dialog = inject(MatDialog);
  private readonly router = inject(Router);
  protected readonly list = rxResource({ stream: () => this.api.list() });

  create(): void {
    this.dialog
      .open<ExhibitionDialogComponent, Exhibition | null, Exhibition>(ExhibitionDialogComponent, {
        data: null,
      })
      .afterClosed()
      .subscribe((e) => {
        if (e) this.router.navigate(['/exhibitions', e.id]);
      });
  }
}
