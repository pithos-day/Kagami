import { createBrowserRouter } from 'react-router';
import { Layout } from './components/Layout.tsx';
import { GuidePage } from './features/guide/GuidePage.tsx';
import { LivePage } from './features/live/LivePage.tsx';
import { RecordedDetailPage } from './features/recorded/RecordedDetailPage.tsx';
import { RecordedPage } from './features/recorded/RecordedPage.tsx';
import { ReservesPage } from './features/reserves/ReservesPage.tsx';
import { RuleEditPage } from './features/rules/RuleEditPage.tsx';
import { RulesPage } from './features/rules/RulesPage.tsx';
import { SearchPage } from './features/search/SearchPage.tsx';

export const router = createBrowserRouter([
  {
    element: <Layout />,
    children: [
      { index: true, element: <GuidePage /> },
      { path: 'live', element: <LivePage /> },
      { path: 'live/:channelId', element: <LivePage /> },
      { path: 'search', element: <SearchPage /> },
      { path: 'reserves', element: <ReservesPage /> },
      { path: 'rules', element: <RulesPage /> },
      { path: 'rules/new', element: <RuleEditPage /> },
      { path: 'rules/:ruleId', element: <RuleEditPage /> },
      { path: 'recorded', element: <RecordedPage /> },
      { path: 'recorded/:recordedId', element: <RecordedDetailPage /> },
    ],
  },
]);
