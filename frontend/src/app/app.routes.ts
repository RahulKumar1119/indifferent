import { Routes } from '@angular/router';
import { LoginComponent, AuthCallbackComponent, authGuard } from './auth';
import { VerifyEmailComponent } from './pages/verify-email/verify-email.component';
import { LandingComponent } from './pages/landing';
import { NotFoundComponent } from './pages/not-found';

export const routes: Routes = [
  { path: '', component: LandingComponent, pathMatch: 'full' },
  { path: 'login', component: LoginComponent },
  { path: 'auth/callback', component: AuthCallbackComponent },
  { path: 'verify-email', component: VerifyEmailComponent },
  // The unsubscribe link in promotional email (#370). No sign-in.
  {
    path: 'unsubscribe',
    loadComponent: () =>
      import('./pages/unsubscribe/unsubscribe.component').then((m) => m.UnsubscribeComponent),
  },
  {
    path: 'dashboard',
    loadComponent: () =>
      import('./pages/dashboard/dashboard.component').then((m) => m.DashboardComponent),
    canActivate: [authGuard],
  },
  {
    path: 'projects',
    loadComponent: () =>
      import('./pages/projects/projects.component').then((m) => m.ProjectsComponent),
    canActivate: [authGuard],
  },
  {
    path: 'projects/new',
    loadComponent: () =>
      import('./pages/create-project/create-project.component').then(
        (m) => m.CreateProjectComponent,
      ),
    canActivate: [authGuard],
  },
  {
    path: 'projects/:id',
    loadComponent: () =>
      import('./pages/projects/project-detail.component').then((m) => m.ProjectDetailComponent),
    canActivate: [authGuard],
  },
  {
    path: 'new',
    loadComponent: () => import('./pages/new/new.component').then((m) => m.NewComponent),
    canActivate: [authGuard],
  },
  {
    path: 'projects/:id/upload',
    loadComponent: () =>
      import('./pages/create-project/upload.component').then((m) => m.UploadComponent),
    canActivate: [authGuard],
  },
  {
    path: 'projects/:id/progress',
    loadComponent: () =>
      import('./pages/progress/progress.component').then((m) => m.ProgressComponent),
    canActivate: [authGuard],
  },
  {
    path: 'projects/:id/preview',
    loadComponent: () =>
      import('./pages/preview/preview.component').then((m) => m.PreviewComponent),
    canActivate: [authGuard],
  },
  {
    path: 'story',
    loadComponent: () => import('./pages/story/story-plan-page.component').then((m) => m.StoryPlanPageComponent),
    canActivate: [authGuard],
  },
  {
    path: 'story/:id',
    loadComponent: () => import('./pages/story/story-plan-editor.component').then((m) => m.StoryPlanEditorComponent),
    canActivate: [authGuard],
    canDeactivate: [(component: { canLeave(): boolean }) => component.canLeave()],
  },
  {
    path: 'shorts',
    loadComponent: () =>
      import('./pages/shorts/shorts-upload.component').then((m) => m.ShortsUploadComponent),
    canActivate: [authGuard],
  },
  {
    path: 'shorts/history',
    loadComponent: () =>
      import('./pages/shorts/shorts-history.component').then((m) => m.ShortsHistoryComponent),
    canActivate: [authGuard],
  },
  {
    path: 'shorts/:id/progress',
    loadComponent: () =>
      import('./pages/shorts/shorts-progress.component').then((m) => m.ShortsProgressComponent),
    canActivate: [authGuard],
  },
  {
    path: 'shorts/:id/thumbnails',
    loadComponent: () =>
      import('./pages/thumbnails/thumbnail-generator.component').then((m) => m.ThumbnailGeneratorComponent),
    canActivate: [authGuard],
  },
  {
    path: 'shorts/:id/clips',
    loadComponent: () =>
      import('./pages/shorts/shorts-gallery.component').then((m) => m.ShortsGalleryComponent),
    canActivate: [authGuard],
  },
  {
    path: 'profile',
    loadChildren: () =>
      import('./pages/profile/profile.routes').then((m) => m.profileRoutes),
    canActivate: [authGuard],
  },
  {
    path: 'features/:slug',
    loadComponent: () =>
      import('./pages/features/feature-page.component').then((m) => m.FeaturePageComponent),
  },
  {
    path: 'shorts-maker',
    loadComponent: () =>
      import('./pages/shorts-maker/shorts-maker.component').then((m) => m.ShortsMakerComponent),
  },
  {
    path: 'use-cases/:slug',
    loadComponent: () =>
      import('./pages/use-cases/use-case.component').then((m) => m.UseCaseComponent),
  },
  {
    path: 'about',
    loadComponent: () =>
      import('./pages/about/about.component').then((m) => m.AboutComponent),
  },
  {
    path: 'contact',
    loadComponent: () =>
      import('./pages/contact/contact.component').then((m) => m.ContactComponent),
  },
  {
    path: 'pricing',
    loadComponent: () => import('./pages/pricing/pricing.component').then((m) => m.PricingComponent),
  },
  {
    path: 'help',
    loadComponent: () =>
      import('./pages/help/help.component').then((m) => m.HelpComponent),
  },
  {
    path: 'account',
    loadComponent: () =>
      import('./pages/account/account.component').then((m) => m.AccountComponent),
    canActivate: [authGuard],
  },
  {
    // What's New (#370): approved release notes, for everyone.
    path: 'whats-new',
    loadComponent: () => import('./pages/whats-new/whats-new.component').then((m) => m.WhatsNewComponent),
  },
  {
    path: 'whats-new/:version',
    loadComponent: () => import('./pages/whats-new/whats-new.component').then((m) => m.WhatsNewComponent),
  },
  {
    // Release announcements (#370). The API decides who is an admin.
    path: 'admin/announcements',
    loadComponent: () =>
      import('./pages/admin/announcements.component').then((m) => m.AnnouncementsComponent),
    canActivate: [authGuard],
  },
  {
    path: 'privacy',
    loadComponent: () =>
      import('./pages/privacy/privacy.component').then((m) => m.PrivacyComponent),
  },
  {
    path: 'terms',
    loadComponent: () =>
      import('./pages/terms/terms.component').then((m) => m.TermsComponent),
  },
  {
    path: 'tools',
    loadComponent: () =>
      import('./pages/tools/tools.component').then((m) => m.ToolsComponent),
  },
  {
    path: 'tools/add-watermark',
    loadComponent: () =>
      import('./pages/tools/watermark/watermark.component').then((m) => m.WatermarkComponent),
  },
  {
    path: 'tools/merge-video',
    loadComponent: () =>
      import('./pages/tools/merge-video/merge-video.component').then((m) => m.MergeVideoComponent),
  },
  {
    // Video to GIF (#379): free, no sign-in, made in the browser.
    path: 'tools/video-to-gif',
    loadComponent: () =>
      import('./pages/tools/video-to-gif/video-to-gif.component').then((m) => m.VideoToGifComponent),
  },
  {
    path: 'tools/infographic-maker',
    loadComponent: () =>
      import('./pages/tools/infographic/infographic-maker.component').then((m) => m.InfographicMakerComponent),
  },
  {
    path: 'blog',
    loadComponent: () =>
      import('./pages/blog/blog.component').then((m) => m.BlogComponent),
  },
  {
    path: 'blog/quiz-videos-youtube',
    loadComponent: () =>
      import('./pages/blog/articles/quiz-videos-youtube.component').then(
        (m) => m.QuizVideosYoutubeComponent,
      ),
  },
  {
    path: 'blog/educational-video-best-practices',
    loadComponent: () =>
      import('./pages/blog/articles/educational-video-best-practices.component').then(
        (m) => m.EducationalVideoBestPracticesComponent,
      ),
  },
  {
    path: 'blog/quiz-file-format-guide',
    loadComponent: () =>
      import('./pages/blog/articles/quiz-file-format-guide.component').then(
        (m) => m.QuizFileFormatGuideComponent,
      ),
  },
  {
    path: 'blog/ai-narration-guide',
    loadComponent: () =>
      import('./pages/blog/articles/ai-narration-guide.component').then(
        (m) => m.AiNarrationGuideComponent,
      ),
  },
  {
    // Data-driven articles (articles.json). The four older articles above keep
    // their own components, and explicit paths win over this parameter route.
    path: 'blog/:slug',
    loadComponent: () =>
      import('./pages/blog/articles/article-page.component').then((m) => m.ArticlePageComponent),
  },
  { path: '**', component: NotFoundComponent },
];
