import { createBrowserRouter, Navigate } from 'react-router';
import { ErrorPage, NotFoundPage } from './components/ErrorPage.tsx';
import { Layout } from './components/Layout.tsx';
import { AboutPage } from './features/about/AboutPage.tsx';
import { AccountPage } from './features/account/AccountPage.tsx';
import { AntennaPage } from './features/antenna/AntennaPage.tsx';
import { AdminOnly } from './features/auth/AdminOnly.tsx';
import { ClipPage } from './features/clips/ClipPage.tsx';
import { ClipsPage } from './features/clips/ClipsPage.tsx';
import { CmLibraryPage } from './features/clips/CmLibraryPage.tsx';
import { FavoriteClipsPage } from './features/clips/FavoriteClipsPage.tsx';
import { GuidePage } from './features/guide/GuidePage.tsx';
import { HistoryPage } from './features/history/HistoryPage.tsx';
import { HomePage } from './features/home/HomePage.tsx';
import { LivePage } from './features/live/LivePage.tsx';
import { RecordedCollectionPage } from './features/recorded/RecordedCollectionPage.tsx';
import { RecordedDetailPage } from './features/recorded/RecordedDetailPage.tsx';
import { RecordedFolderPage } from './features/recorded/RecordedFolderPage.tsx';
import { RecordedPage } from './features/recorded/RecordedPage.tsx';
import { TrashPage } from './features/recorded/TrashPage.tsx';
import { ReservesPage } from './features/reserves/ReservesPage.tsx';
import { RuleEditPage } from './features/rules/RuleEditPage.tsx';
import { RulesPage } from './features/rules/RulesPage.tsx';
import {
  CmSettingsPage,
  EncodingPage,
  HistorySettingsPage,
  OnAirSettingsPage,
  StoragePage,
  UsersPage,
} from './features/settings/AdminSettingsPages.tsx';
import { AppearancePage } from './features/settings/AppearancePage.tsx';
import { ChannelsPage } from './features/settings/ChannelsPage.tsx';
import { ExperimentalPage } from './features/settings/ExperimentalPage.tsx';
import { KeyboardPage } from './features/settings/KeyboardPage.tsx';
import { NotificationsPage } from './features/settings/NotificationsPage.tsx';
import { SettingsIndex, SettingsLayout } from './features/settings/SettingsLayout.tsx';
import { RemotePage } from './features/tv/RemotePage.tsx';
import { TvAppearancePage } from './features/tv/TvAppearancePage.tsx';
import { TvErrorPage } from './features/tv/TvErrorPage.tsx';
import { TvPage } from './features/tv/TvPage.tsx';
import { hasExperimentalFeatures } from './lib/experimental.ts';

export const router = createBrowserRouter([
  // テレビにつないだ端末で全画面に開く視聴用ページ。ログインせず、管理者が登録した TV のトークンで動く
  { path: 'tv', element: <TvPage />, errorElement: <TvErrorPage /> },
  {
    element: <Layout />,
    errorElement: <ErrorPage />,
    children: [
      {
        // 1 つの画面のエラーでは、ヘッダーを残してほかの画面へ移れるようにする
        errorElement: <ErrorPage />,
        children: [
          { index: true, element: <HomePage /> },
          { path: 'guide', element: <GuidePage /> },
          // 検索は番組表に統合した
          { path: 'search', element: <Navigate to="/guide" replace /> },
          // ライブはトップページに統合した。チャンネルを選んだ視聴画面（/live/:channelId）は残す
          { path: 'live', element: <Navigate to="/" replace /> },
          { path: 'live/:channelId', element: <LivePage /> },
          { path: 'reserves', element: <ReservesPage /> },
          {
            path: 'reserves/rules',
            element: (
              <AdminOnly>
                <RulesPage />
              </AdminOnly>
            ),
          },
          {
            path: 'reserves/rules/new',
            element: (
              <AdminOnly>
                <RuleEditPage />
              </AdminOnly>
            ),
          },
          {
            path: 'reserves/rules/:ruleId',
            element: (
              <AdminOnly>
                <RuleEditPage />
              </AdminOnly>
            ),
          },
          { path: 'recorded', element: <RecordedPage /> },
          { path: 'recorded/mine', element: <RecordedCollectionPage kind="mine" /> },
          { path: 'recorded/favorites', element: <RecordedCollectionPage kind="favorites" /> },
          { path: 'recorded/favorites/clips', element: <FavoriteClipsPage /> },
          { path: 'history', element: <HistoryPage /> },
          // ゴミ箱は全員が使う（一般ユーザーは自分のクリップだけ。録画は server が管理者にだけ返す）
          { path: 'recorded/trash', element: <TrashPage /> },
          { path: 'recorded/clips', element: <ClipsPage /> },
          { path: 'recorded/cm', element: <CmLibraryPage /> },
          { path: 'clips/:clipId', element: <ClipPage /> },
          { path: 'recorded/folders/:folderId', element: <RecordedFolderPage /> },
          { path: 'recorded/:recordedId', element: <RecordedDetailPage /> },
          // アカウントは設定のページに移した
          { path: 'account', element: <Navigate to="/settings/account" replace /> },
          {
            path: 'settings',
            element: <SettingsLayout />,
            children: [
              { index: true, element: <SettingsIndex /> },
              { path: 'account', element: <AccountPage /> },
              { path: 'appearance', element: <AppearancePage /> },
              { path: 'channels', element: <ChannelsPage /> },
              { path: 'notifications', element: <NotificationsPage /> },
              { path: 'keyboard', element: <KeyboardPage /> },
              {
                path: 'storage',
                element: (
                  <AdminOnly>
                    <StoragePage />
                  </AdminOnly>
                ),
              },
              {
                path: 'history',
                element: (
                  <AdminOnly>
                    <HistorySettingsPage />
                  </AdminOnly>
                ),
              },
              {
                path: 'on-air',
                element: (
                  <AdminOnly>
                    <OnAirSettingsPage />
                  </AdminOnly>
                ),
              },
              {
                path: 'encoding',
                element: (
                  <AdminOnly>
                    <EncodingPage />
                  </AdminOnly>
                ),
              },
              {
                path: 'users',
                element: (
                  <AdminOnly>
                    <UsersPage />
                  </AdminOnly>
                ),
              },
              {
                path: 'antenna',
                element: (
                  <AdminOnly>
                    <AntennaPage />
                  </AdminOnly>
                ),
              },
              {
                path: 'cm',
                element: (
                  <AdminOnly>
                    <CmSettingsPage />
                  </AdminOnly>
                ),
              },
              {
                path: 'experimental',
                // 試験的な機能が 1 つもないときはメニューに出さないので、直接開いたときも設定の最初へ飛ばす
                element: hasExperimentalFeatures() ? (
                  <ExperimentalPage />
                ) : (
                  <Navigate to="/settings" replace />
                ),
              },
            ],
          },
          { path: 'about', element: <AboutPage /> },
          // スマホから TV を操作するページ
          { path: 'remote', element: <RemotePage /> },
          { path: 'remote/:tvId', element: <RemotePage /> },
          { path: 'remote/:tvId/appearance', element: <TvAppearancePage /> },
          { path: '*', element: <NotFoundPage /> },
        ],
      },
    ],
  },
]);
