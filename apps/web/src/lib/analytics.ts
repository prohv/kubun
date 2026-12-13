import posthog from 'posthog-js'

let initialized = false

interface AnalyticsEnv {
  key?: string
  host?: string
}

/**
 * Initialize PostHog product analytics with privacy-first defaults.
 * No-ops when VITE_POSTHOG_KEY is unset (local dev, tests).
 */
export function initAnalytics(env: AnalyticsEnv = {
  key: import.meta.env.VITE_POSTHOG_KEY,
  host: import.meta.env.VITE_POSTHOG_HOST,
}): boolean {
  if (initialized) return true
  const key = env.key?.trim()
  if (!key) return false

  posthog.init(key, {
    api_host: env.host?.trim() || 'https://us.i.posthog.com',
    autocapture: false,
    capture_pageview: true,
    mask_all_text: true,
    mask_all_element_attributes: true,
    respect_dnt: true,
  })

  initialized = true
  return true
}

/** Identify a user solely by internal UUID (never email or PII). */
export function identifyUser(userId: string): void {
  if (!initialized || !userId) return
  posthog.identify(userId)
}

/** Track an explicit product event without capturing message content. */
export function trackEvent(event: string, properties?: Record<string, unknown>): void {
  if (!initialized) return
  posthog.capture(event, properties)
}

/** Clear PostHog identity on logout. */
export function resetAnalytics(): void {
  if (!initialized) return
  posthog.reset()
}
