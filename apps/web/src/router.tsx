import { createBrowserRouter } from 'react-router';
import { Layout } from './components/Layout.tsx';
import { GuidePage } from './features/guide/GuidePage.tsx';
import { ReservesPage } from './features/reserves/ReservesPage.tsx';
import { RuleEditPage } from './features/rules/RuleEditPage.tsx';
import { RulesPage } from './features/rules/RulesPage.tsx';

export const router = createBrowserRouter([
  {
    element: <Layout />,
    children: [
      { index: true, element: <GuidePage /> },
      { path: 'reserves', element: <ReservesPage /> },
      { path: 'rules', element: <RulesPage /> },
      { path: 'rules/new', element: <RuleEditPage /> },
      { path: 'rules/:ruleId', element: <RuleEditPage /> },
    ],
  },
]);
