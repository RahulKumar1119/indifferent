import { HttpErrorResponse } from '@angular/common/http';

/**
 * The API refuses every "make something" request (a story plan, a project, a
 * Short) from a password account whose email address is not confirmed yet:
 * 403 EMAIL_NOT_VERIFIED (backend/internal/api/emailverify.go). Trying again
 * gives the same answer until the link in the email is opened, so pages treat
 * it as final and stop sending (#403).
 */
export const EMAIL_NOT_VERIFIED = 'EMAIL_NOT_VERIFIED';

export function isEmailNotVerified(err: unknown): boolean {
  if (!(err instanceof HttpErrorResponse) || err.status !== 403) return false;
  return (err.error as { code?: unknown } | null)?.code === EMAIL_NOT_VERIFIED;
}

/** What the page says. The banner at the top of the page offers a new link. */
export const EMAIL_HELD_TITLE = 'Confirm your email first';
export const EMAIL_HELD_MESSAGE =
  'We sent a link to your email address. Open it, then try again. To get a new link, use Send the email again at the top of this page.';
