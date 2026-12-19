/**
 * @file suiteForm.ts
 * @description The rule for the answers a suite install needs (household name, the admin's name and e-mail), kept in step with the server's: names of 1 to 80 characters and an address that looks like one (the server has the last word).
 * Used by: the suite store's screens (first-run apps step, suite section of New app).
 */
export interface SuiteFormValues {
  householdName: string;
  adminName: string;
  email: string;
}

/** What to fix before an install can start, in plain words, or null. */
export function suiteFormProblem(form: SuiteFormValues): string | null {
  const household = form.householdName.trim();
  const admin = form.adminName.trim();
  if (household === '' || [...household].length > 80) return 'Give the household a name.';
  if (admin === '' || [...admin].length > 80) return 'Give the admin a name.';
  if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(form.email.trim()) || form.email.trim().length > 254) return 'Give the admin an e-mail address.';
  return null;
}
