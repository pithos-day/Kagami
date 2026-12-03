import { createBrowserRouter } from 'react-router';
import { Layout } from './components/Layout.tsx';
import { AccountPage } from './features/account/AccountPage.tsx';
import { AdminOnly } from './features/auth/AdminOnly.tsx';
import { GuidePage } from './features/guide/GuidePage.tsx';
import { LivePage } from './features/live/LivePage.tsx';
import { RecordedDetailPage } from './features/recorded/RecordedDetailPage.tsx';
import { RecordedPage } from './features/recorded/RecordedPage.tsx';
import { ReservesPage } from './features/reserves/ReservesPage.tsx';
import { RuleEditPage } from './features/rules/RuleEditPage.tsx';
import { RulesPage } from './features/rules/RulesPage.tsx';
import { SearchPage } from './features/search/SearchPage.tsx';
import { UsersPage } from './features/users/UsersPage.tsx';

export const router = createBrowserRouter([
  {
    element: <Layout />,
    children: [
      { index: true, element: <GuidePage /> },
      { path: 'live', element: <LivePage /> },
      { path: 'live/:channelId', element: <LivePage /> },
      { path: 'search', element: <SearchPage /> },
      { path: 'reserves', element: <ReservesPage /> },
      {
        path: 'rules',
        element: (
          <AdminOnly>
            <RulesPage />
          </AdminOnly>
        ),
      },
      {
        path: 'rules/new',
        element: (
          <AdminOnly>
            <RuleEditPage />
          </AdminOnly>
        ),
      },
      {
        path: 'rules/:ruleId',
        element: (
          <AdminOnly>
            <RuleEditPage />
          </AdminOnly>
        ),
      },
      { path: 'recorded', element: <RecordedPage /> },
      { path: 'recorded/:recordedId', element: <RecordedDetailPage /> },
      {
        path: 'users',
        element: (
          <AdminOnly>
            <UsersPage />
          </AdminOnly>
        ),
      },
      { path: 'account', element: <AccountPage /> },
    ],
  },
]);
