import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { vi } from 'vitest'
import App from './App'
import { ApiError } from './lib/api'

const apiRequestMock = vi.fn()

vi.mock('./lib/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('./lib/api')>()
  return {
    ...actual,
    apiRequest: (...args: unknown[]) => apiRequestMock(...args),
  }
})

function renderApp() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <App />
    </QueryClientProvider>,
  )
}

describe('App auth flow', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('renders Google login when unauthenticated', async () => {
    apiRequestMock.mockRejectedValueOnce(new ApiError(401, 'authentication required'))
    renderApp()
    expect(await screen.findByRole('link', { name: /continue with google/i })).toBeInTheDocument()
  })

  it('renders username onboarding when needs_username is true', async () => {
    apiRequestMock.mockResolvedValueOnce({
      user: {
        id: 'u-1',
        username: '',
        display_name: 'Alice',
        email: 'alice@example.com',
        avatar_url: '',
        needs_username: true,
      },
    })
    renderApp()
    expect(await screen.findByRole('heading', { name: /choose a username/i })).toBeInTheDocument()
  })

  it('renders authenticated workspace when onboarded', async () => {
    apiRequestMock.mockImplementation((path: string) => {
      if (path === '/auth/session') {
        return Promise.resolve({
          user: {
            id: 'u-1',
            username: 'alice',
            display_name: 'Alice',
            email: 'alice@example.com',
            avatar_url: '',
            needs_username: false,
          },
        })
      }
      if (path === '/conversations') {
        return Promise.resolve({ conversations: [] })
      }
      return Promise.resolve({})
    })
    renderApp()
    expect(await screen.findByText('@alice')).toBeInTheDocument()
    expect(await screen.findByText(/no conversations yet/i)).toBeInTheDocument()
  })
})
