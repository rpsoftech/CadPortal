import { Routes } from '@angular/router';
import {
  authGuard,
  billingKindGuard,
  guestGuard,
  homeGuard,
  moduleGuard,
  roleGuard,
} from './core/guards';
import { flowLeaveGuard } from './chatbot/flow-leave.guard';
import { billingLeaveGuard } from './features/billing/billing-leave.guard';

const portalRoles = roleGuard('admin', 'designer', 'production');
const stallRoles = roleGuard('admin', 'designer', 'reception');
const ordersOn = moduleGuard('orders');
const costingOn = moduleGuard('costing');
const exhibitionsOn = moduleGuard('exhibitions');
const chatbotOn = moduleGuard('chatbot');

export const routes: Routes = [
  {
    path: 'login',
    title: 'Sign in',
    canActivate: [guestGuard],
    loadComponent: () => import('./features/login/login.component').then((m) => m.LoginComponent),
  },
  {
    path: 'forgot-password',
    title: 'Forgot password',
    canActivate: [guestGuard],
    loadComponent: () =>
      import('./features/password-reset/forgot-password.component').then(
        (m) => m.ForgotPasswordComponent,
      ),
  },
  {
    // Open to everyone: the link in the email may be opened in a browser where someone else is signed in.
    path: 'reset-password',
    title: 'Choose a new password',
    loadComponent: () =>
      import('./features/password-reset/reset-password.component').then(
        (m) => m.ResetPasswordComponent,
      ),
  },
  {
    // The exhibition visitor form: open to everyone, a stall QR code opens it.
    path: 'visit/:token',
    title: 'Visitor form',
    loadComponent: () =>
      import('./features/exhibitions/visit.component').then((m) => m.VisitComponent),
  },
  {
    // A stall visitor's own page of designs to pick and send as an order request: open to everyone
    // with the link.
    path: 'pick/:token',
    title: 'Pick your designs',
    loadComponent: () =>
      import('./features/exhibitions/pick.component').then((m) => m.PickComponent),
  },
  {
    path: '',
    canActivate: [authGuard],
    children: [
      {
        path: '',
        pathMatch: 'full',
        title: 'Catalog',
        canActivate: [homeGuard],
        loadComponent: () =>
          import('./features/catalog/catalog.component').then((m) => m.CatalogComponent),
      },
      {
        path: 'designs/:code',
        title: 'Design',
        canActivate: [portalRoles],
        loadComponent: () =>
          import('./features/design-detail/design-detail.component').then(
            (m) => m.DesignDetailComponent,
          ),
      },
      {
        path: 'designs/:code/variations/:variationId/edit',
        title: 'Edit variation',
        canActivate: [roleGuard('admin', 'designer')],
        loadComponent: () =>
          import('./features/variation-editor/variation-editor.component').then(
            (m) => m.VariationEditorComponent,
          ),
      },
      {
        path: 'orders',
        title: 'Orders',
        canActivate: [portalRoles, ordersOn],
        loadComponent: () =>
          import('./features/orders/orders.component').then((m) => m.OrdersComponent),
      },
      {
        path: 'orders/new',
        title: 'New order',
        canActivate: [roleGuard('admin', 'designer'), ordersOn],
        loadComponent: () =>
          import('./features/orders/order-new.component').then((m) => m.OrderNewComponent),
      },
      {
        path: 'orders/:id',
        title: 'Order',
        canActivate: [portalRoles, ordersOn],
        loadComponent: () =>
          import('./features/orders/order-detail.component').then((m) => m.OrderDetailComponent),
      },
      {
        path: 'exhibitions',
        title: 'Exhibitions',
        canActivate: [stallRoles, exhibitionsOn],
        loadComponent: () =>
          import('./features/exhibitions/exhibitions.component').then(
            (m) => m.ExhibitionsComponent,
          ),
      },
      {
        path: 'exhibitions/:id',
        title: 'Exhibition',
        canActivate: [stallRoles, exhibitionsOn],
        loadComponent: () =>
          import('./features/exhibitions/exhibition-detail.component').then(
            (m) => m.ExhibitionDetailComponent,
          ),
      },
      {
        path: 'exhibitions/:id/orders/new',
        title: 'New exhibition order',
        canActivate: [stallRoles, exhibitionsOn],
        loadComponent: () =>
          import('./features/exhibitions/ex-order.component').then((m) => m.ExOrderComponent),
      },
      {
        path: 'exhibition-orders/:orderId',
        title: 'Exhibition order',
        canActivate: [stallRoles, exhibitionsOn],
        loadComponent: () =>
          import('./features/exhibitions/ex-order.component').then((m) => m.ExOrderComponent),
      },
      {
        path: 'customers',
        title: 'Customers',
        canActivate: [stallRoles, exhibitionsOn],
        loadComponent: () =>
          import('./features/customers/customers.component').then((m) => m.CustomersComponent),
      },
      {
        path: 'customers/:id',
        title: 'Customer',
        canActivate: [stallRoles, exhibitionsOn],
        loadComponent: () =>
          import('./features/customers/customer-detail.component').then(
            (m) => m.CustomerDetailComponent,
          ),
      },
      {
        path: 'master-data',
        title: 'Master data',
        canActivate: [roleGuard('admin')],
        loadComponent: () =>
          import('./features/master-data/master-data.component').then((m) => m.MasterDataComponent),
      },
      {
        path: 'removed',
        title: 'Removed',
        canActivate: [roleGuard('admin', 'designer')],
        loadComponent: () =>
          import('./features/removed/removed.component').then((m) => m.RemovedComponent),
      },
      {
        path: 'billing',
        title: 'Billing',
        canActivate: [stallRoles],
        loadComponent: () =>
          import('./features/billing/billing.component').then((m) => m.BillingComponent),
      },
      {
        path: 'billing/new/:kind',
        title: 'New billing entry',
        canActivate: [stallRoles, billingKindGuard],
        canDeactivate: [billingLeaveGuard],
        loadComponent: () =>
          import('./features/billing/billing-doc.component').then((m) => m.BillingDocComponent),
      },
      {
        path: 'billing/stock', // before billing/:id
        title: 'Stock',
        canActivate: [roleGuard('admin', 'designer')],
        loadComponent: () =>
          import('./features/billing/billing-stock.component').then((m) => m.BillingStockComponent),
      },
      {
        path: 'billing/:id',
        title: 'Billing entry',
        canActivate: [stallRoles],
        canDeactivate: [billingLeaveGuard],
        loadComponent: () =>
          import('./features/billing/billing-doc.component').then((m) => m.BillingDocComponent),
      },
      {
        path: 'costing-sheets',
        title: 'Costing sheets',
        canActivate: [roleGuard('admin', 'designer'), costingOn],
        loadComponent: () =>
          import('./features/costing-sheets/costing-sheets.component').then(
            (m) => m.CostingSheetsComponent,
          ),
      },
      {
        path: 'costing-sheets/:id',
        title: 'Costing sheet',
        canActivate: [roleGuard('admin', 'designer'), costingOn],
        loadComponent: () =>
          import('./features/costing-sheets/costing-sheet-detail.component').then(
            (m) => m.CostingSheetDetailComponent,
          ),
      },
      {
        path: 'whatsapp/bulk',
        title: 'Message to many visitors',
        canActivate: [roleGuard('admin'), exhibitionsOn],
        loadComponent: () =>
          import('./features/whatsapp/bulk-message.component').then((m) => m.BulkMessageComponent),
      },
      {
        path: 'chatbot',
        title: 'Chat bot',
        canActivate: [roleGuard('admin'), chatbotOn],
        loadComponent: () =>
          import('./chatbot/chatbot-page.component').then((m) => m.ChatbotPageComponent),
      },
      {
        path: 'chatbot/flows/:id',
        title: 'Chat flow',
        canActivate: [roleGuard('admin'), chatbotOn],
        canDeactivate: [flowLeaveGuard],
        loadComponent: () =>
          import('./chatbot/flow-editor.component').then((m) => m.FlowEditorComponent),
      },
      {
        path: 'settings',
        title: 'Settings',
        canActivate: [roleGuard('admin')],
        loadComponent: () =>
          import('./features/settings/settings.component').then((m) => m.SettingsComponent),
      },
      {
        path: 'audit',
        title: 'Audit log',
        canActivate: [roleGuard('admin')],
        loadComponent: () =>
          import('./features/audit/audit.component').then((m) => m.AuditComponent),
      },
      {
        path: 'backups',
        title: 'Backups',
        canActivate: [roleGuard('admin')],
        loadComponent: () =>
          import('./features/backups/backups.component').then((m) => m.BackupsComponent),
      },
      {
        path: 'users',
        title: 'Users',
        canActivate: [roleGuard('admin')],
        loadComponent: () =>
          import('./features/users/users.component').then((m) => m.UsersComponent),
      },
    ],
  },
  { path: '**', redirectTo: '' },
];
