export const minPasswordLength = 12

/** Checks a new password before it is sent; the server checks again. */
export function passwordProblem(password: string, confirm: string, email = ''): string {
  if ([...password].length < minPasswordLength) return `Use at least ${minPasswordLength} characters.`
  if (email && password.trim().toLowerCase() === email.trim().toLowerCase()) return 'Do not use your email address as the password.'
  if (password !== confirm) return 'The passwords do not match.'
  return ''
}

/** Only follow local redirects after sign-in. */
export function safeRedirect(path?: string): string {
  if (!path || !path.startsWith('/') || path.startsWith('//') || path.includes('\\')) return '/'
  return path
}
