import { vi } from 'vitest'

const posthogMock = {
  init: vi.fn(),
  identify: vi.fn(),
  capture: vi.fn(),
  reset: vi.fn(),
}

vi.mock('posthog-js', () => ({
  default: posthogMock,
}))

describe('analytics', () => {
  beforeEach(() => {
    vi.resetModules()
    vi.clearAllMocks()
  })

  it('no-ops when VITE_POSTHOG_KEY is empty', async () => {
    const { initAnalytics, identifyUser, trackEvent } = await import('./analytics')
    expect(initAnalytics({ key: '' })).toBe(false)
    identifyUser('user-123')
    trackEvent('test_event')
    expect(posthogMock.init).not.toHaveBeenCalled()
    expect(posthogMock.identify).not.toHaveBeenCalled()
    expect(posthogMock.capture).not.toHaveBeenCalled()
  })

  it('initializes with privacy-safe defaults when key is provided', async () => {
    const { initAnalytics, identifyUser, trackEvent, resetAnalytics } = await import('./analytics')
    expect(initAnalytics({ key: 'phc_test_key', host: 'https://eu.i.posthog.com' })).toBe(true)

    expect(posthogMock.init).toHaveBeenCalledWith(
      'phc_test_key',
      expect.objectContaining({
        api_host: 'https://eu.i.posthog.com',
        autocapture: false,
        mask_all_text: true,
        mask_all_element_attributes: true,
        respect_dnt: true,
      }),
    )

    identifyUser('user-uuid-1')
    expect(posthogMock.identify).toHaveBeenCalledWith('user-uuid-1')

    trackEvent('manual_refresh_clicked', { category: 'Work' })
    expect(posthogMock.capture).toHaveBeenCalledWith('manual_refresh_clicked', { category: 'Work' })

    resetAnalytics()
    expect(posthogMock.reset).toHaveBeenCalledTimes(1)
  })
})
