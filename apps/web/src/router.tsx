import { createBrowserRouter } from 'react-router';
import { Layout } from './components/Layout.tsx';
import { GuidePage } from './features/guide/GuidePage.tsx';
import { ReservesPage } from './features/reserves/ReservesPage.tsx';

export const router = createBrowserRouter([
  {
    element: <Layout />,
    children: [
      { index: true, element: <GuidePage /> },
      { path: 'reserves', element: <ReservesPage /> },
    ],
  },
]);
